package attempt

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/aleemkin/reka-commerce/coordination"
	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-platform/telemetry"
)

func (s *Service) SubmitAudio(ctx context.Context, attemptID string, audioBytes []byte) (*AudioSubmitResult, error) {
	original, err := s.AuthorizeAttempt(ctx, attemptID)
	if err != nil {
		return nil, err
	}
	if original.PipelineState != "awaiting_input" && original.PipelineState != "failed" {
		return nil, ErrConflict
	}
	if len(audioBytes) == 0 {
		return nil, fmt.Errorf("empty audio payload")
	}
	if s.speechService == nil || s.jobQueue == nil {
		return nil, fmt.Errorf("audio processing unavailable")
	}
	res, err := s.speechService.ProcessAndTranscribe(ctx, speech.TranscribeRequest{AudioData: audioBytes})
	if err != nil {
		return nil, fmt.Errorf("audio processing: %w", err)
	}
	now := s.clock.Now().UnixMilli()
	transcript := res.Text
	duration := res.SpeechMS
	size := len(audioBytes)
	err = s.attemptRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		bound := db.Bind(tx)
		query := `SELECT id FROM vaults WHERE id=? FOR UPDATE`
		var id string
		if err := bound.QueryRowContext(ctx, query, original.VaultID).Scan(&id); err != nil {
			return err
		}
		attempts := s.attemptRepo.WithTx(tx)
		current, err := attempts.GetAttemptByID(ctx, attemptID)
		if err != nil {
			return err
		}
		if current == nil || current.Rev != original.Rev {
			return ErrConflict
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
			if err := bound.QueryRowContext(ctx, `SELECT id FROM jobs WHERE dedupe_key=?`, fmt.Sprintf("eval:%s:%d", attemptID, original.Rev)).Scan(&jobID); err != nil {
				return err
			}
			principal, _ := identity.Require(ctx)
			if err := coordination.TransferHold(ctx, tx, principal.UserID, hold, jobID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.jobQueue.Notify()
	return &AudioSubmitResult{AttemptID: attemptID, Transcript: transcript, Status: "processing"}, nil
}

// ReserveAudio admits funds before any request buffering or ASR operation.
func (s *Service) ReserveAudio(ctx context.Context, attemptID string, engine *commerce.Client) (context.Context, func(), error) {
	admissionCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	a, err := s.AuthorizeAttempt(admissionCtx, attemptID)
	if err != nil {
		return ctx, func() {}, err
	}
	if a.PipelineState != "awaiting_input" && a.PipelineState != "failed" {
		return ctx, func() {}, ErrConflict
	}
	principal, _ := identity.Require(ctx)
	mode := "balanced"
	if err = db.Bind(s.attemptRepo.DB().Reader()).QueryRowContext(admissionCtx, `SELECT COALESCE(model_mode,'balanced') FROM vault_settings WHERE vault_id=?`, a.VaultID).Scan(&mode); err != nil && err != sql.ErrNoRows {
		return ctx, func() {}, err
	}
	model := s.jobQueue.ModelForMode(mode)
	rate, err := engine.ResolveRate(admissionCtx, model)
	if err != nil && engine.Mode() == commerce.ModeEnforced {
		return ctx, func() {}, err
	}
	hold, err := engine.ReserveHold(admissionCtx, principal.UserID, fmt.Sprintf("audio:%s:%d:%s", attemptID, a.Rev, s.idGen.NewID()), model, rate.Version)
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
	return jobs.WithAudioReservation(ctx, hold.ID, model, rate.Version, mode), release, nil
}
