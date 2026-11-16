package attempt

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/practice"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

func (s *Service) SubmitAudio(ctx context.Context, attemptID string, audioBytes []byte) (*AudioSubmitResult, error) {
	original, err := s.AuthorizeAttempt(ctx, attemptID)
	if err != nil {
		return nil, err
	}
	if len(audioBytes) == 0 {
		return nil, fmt.Errorf("empty audio payload")
	}
	if s.speechService == nil || s.jobQueue == nil {
		return nil, fmt.Errorf("audio processing unavailable")
	}
	language := "auto"
	if settings, err := knowledge.NewVaultRepo(s.attemptRepo.DB()).GetSettings(ctx, original.VaultID); err != nil {
		return nil, err
	} else if settings != nil {
		language = settings.Language
	}
	digestBytes := sha256.Sum256(audioBytes)
	digest := hex.EncodeToString(digestBytes[:])
	owner := s.idGen.NewID()
	var accepted bool
	var invalidated bool
	err = s.attemptRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		if err := db.LockVault(ctx, tx, original.VaultID); err != nil {
			return err
		}
		current, err := s.attemptRepo.WithTx(tx).GetAttemptByID(ctx, attemptID)
		if err != nil {
			return err
		}
		if current == nil {
			return ErrConflict
		}
		var previous, active sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT upload_digest,upload_owner FROM attempts WHERE id=$1", attemptID).Scan(&previous, &active); err != nil {
			return err
		}
		if current.Takes > 0 && previous.Valid && previous.String == digest {
			accepted = true
			return nil
		}
		if current.PipelineState != "awaiting_input" || current.Rev != original.Rev || active.Valid {
			return ErrConflict
		}
		_, _, valid, _, err := s.attemptRepo.WithTx(tx).PendingDetails(ctx, current)
		if err != nil {
			return err
		}
		if !valid {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE attempts SET upload_owner=$2,upload_digest=$3,upload_until=$4,idempotency_key=$5 WHERE id=$1`, attemptID, owner, digest, time.Now().Add(2*time.Minute).UnixMilli(), attemptID+":"+digest)
		return err
	})
	if err != nil {
		return nil, err
	}
	if accepted {
		current, err := s.attemptRepo.GetAttemptByID(ctx, attemptID)
		if err != nil {
			return nil, err
		}
		transcript := ""
		if current.Transcript != nil {
			transcript = *current.Transcript
		}
		return &AudioSubmitResult{AttemptID: attemptID, Transcript: transcript, Status: "processing"}, nil
	}
	res, err := s.speechService.ProcessAndTranscribe(ctx, speech.TranscribeRequest{AudioData: audioBytes, Language: language})
	if err == nil && strings.TrimSpace(res.Text) == "" {
		err = speech.ErrEmptyAudio
	}
	if err != nil {
		// A known validation/capacity rejection can be retried. An uncertain dispatched call
		// remains owned until explicit recovery so a lost provider response is not replayed.
		cleanup, stopCleanup := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stopCleanup()
		if !errors.Is(err, asr.ErrOutcomeUnknown) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			_, _ = s.attemptRepo.DB().Writer().ExecContext(cleanup, "UPDATE attempts SET upload_owner=NULL,upload_until=NULL WHERE id=$1 AND upload_owner=$2", attemptID, owner)
		}
		return nil, fmt.Errorf("audio processing: %w", err)
	}
	now := s.clock.Now().UnixMilli()
	transcript := res.Text
	duration := res.SpeechMS
	size := len(audioBytes)
	err = s.attemptRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		if err := db.LockVault(ctx, tx, original.VaultID); err != nil {
			return err
		}
		attempts := s.attemptRepo.WithTx(tx)
		current, err := attempts.GetAttemptByID(ctx, attemptID)
		if err != nil {
			return err
		}
		var active string
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(upload_owner,'') FROM attempts WHERE id=$1", attemptID).Scan(&active); err != nil {
			return err
		}
		if current == nil || current.Rev != original.Rev || active != owner || current.PipelineState != "awaiting_input" {
			return ErrConflict
		}
		_, _, valid, _, err := attempts.PendingDetails(ctx, current)
		if err != nil {
			return err
		}
		if !valid {
			invalidated = true
			_, err = tx.ExecContext(ctx, "UPDATE attempts SET pipeline_state='cancelled',upload_owner=NULL,upload_until=NULL,rev=rev+1 WHERE id=$1", attemptID)
			return err
		}
		take := &practice.AttemptTake{AttemptID: attemptID, TakeNo: current.Takes + 1, AudioBytes: &size, DurationMS: &duration, Transcript: &transcript, CreatedAt: now}
		if err := attempts.AddTake(ctx, take); err != nil {
			return err
		}
		if err := attempts.UpdateAttemptTranscript(ctx, attemptID, transcript, "{}", fmt.Sprintf(`{"speech_ms":%d}`, duration), now); err != nil {
			return err
		}
		if err := s.jobQueue.EnqueueTx(ctx, s.jobQueue.Repo.WithTx(tx), "evaluate_attempt", 0, map[string]string{"attempt_id": attemptID}, fmt.Sprintf("eval:%s:%d", attemptID, original.Rev), 0); err != nil {
			return err
		}
		if hold := jobs.AudioHold(ctx); hold != "" && s.jobQueue.Commerce != nil {
			var jobID string
			if err := db.Bind(tx).QueryRowContext(ctx, `SELECT id FROM jobs WHERE dedupe_key=?`, fmt.Sprintf("eval:%s:%d", attemptID, original.Rev)).Scan(&jobID); err != nil {
				return err
			}
			principal, _ := identity.Require(ctx)
			if err := accounting.TransferHold(ctx, tx, principal.UserID, hold, jobID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE attempts SET submitted_at=$2,upload_owner=NULL,upload_until=NULL WHERE id=$1 AND upload_owner=$3", attemptID, now, owner)
		return err
	})
	if err != nil {
		return nil, err
	}
	if invalidated {
		return nil, ErrConflict
	}
	s.jobQueue.Notify()
	return &AudioSubmitResult{AttemptID: attemptID, Transcript: transcript, Status: "processing"}, nil
}

// ReserveAudio admits funds before any request buffering or ASR operation.
func (s *Service) ReserveAudio(ctx context.Context, attemptID string, engine commerce.Backend) (context.Context, func(), error) {
	admissionCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	a, err := s.AuthorizeAttempt(admissionCtx, attemptID)
	if err != nil {
		return ctx, func() {}, err
	}
	if a.Takes > 0 {
		return ctx, func() {}, nil
	}
	if a.PipelineState != "awaiting_input" {
		return ctx, func() {}, ErrConflict
	}
	if s.jobQueue != nil && s.jobQueue.PersonalAI {
		return ctx, func() {}, nil
	}
	principal, _ := identity.Require(ctx)
	rate, err := engine.ResolveRate(admissionCtx)
	if err != nil && engine.Mode() == commerce.ModeEnforced {
		return ctx, func() {}, err
	}
	hold, err := engine.ReserveHold(admissionCtx, principal.UserID, fmt.Sprintf("audio:%s:%d:%s", attemptID, a.Rev, s.idGen.NewID()), rate.Version, engine.Config().TaskNeuronCeilings.For("evaluate_attempt"))
	if err != nil {
		return ctx, func() {}, err
	}
	release := func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		// ReleaseHold checks transfer ownership under the account lock, so a
		// committed evaluation keeps its funds even when request cleanup races it.
		if err := engine.ReleaseHold(cleanup, principal.UserID, hold.ID); err != nil {
			telemetry.Event(cleanup, "accounting.failure")
			slog.ErrorContext(cleanup, "releasing audio billing hold failed", "hold_id", hold.ID, "error", err)
		}
	}
	return jobs.WithAudioReservation(ctx, hold.ID, rate.Version), release, nil
}
