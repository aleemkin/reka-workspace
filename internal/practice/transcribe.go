package practice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
	"github.com/aleemkin/reka/internal/speech"
	"github.com/aleemkin/reka/internal/speech/audio"
	"github.com/aleemkin/reka/internal/speech/recordings"
)

type RecordingReader interface {
	Read(context.Context, string, string, int64) ([]byte, error)
}

type transcriptionJob struct {
	AttemptID string `json:"attempt_id"`
	Revision  int    `json:"revision"`
}

func (j transcriptionJob) key() string {
	return fmt.Sprintf("transcribe:%s:%d", j.AttemptID, j.Revision)
}

func RegisterTranscription(runner *jobs.Runner, st *store.Store, queue *jobs.JobQueue, objects RecordingReader, service *speech.Service, clock model.Clock) {
	runner.RegisterHandler("transcribe_attempt", func(ctx context.Context, payload []byte) error {
		var job transcriptionJob
		if err := json.Unmarshal(payload, &job); err != nil {
			return jobs.MarkNonRetryable(err)
		}
		a, err := st.Attempts().GetAttemptByID(ctx, job.AttemptID)
		if err != nil || a == nil || a.Rev != job.Revision {
			return err
		}
		if a.PipelineState == "transcribing" {
			return jobs.MarkNonRetryable(errors.New("previous transcription outcome unknown"))
		}
		if a.PipelineState != "received" {
			return nil
		}
		if a.RecordingDispatches >= 3 {
			return jobs.MarkNonRetryable(errors.New("recording dispatch retry limit reached"))
		}
		if a.RecordingKey == nil || a.RecordingETag == nil || a.RecordingSize == nil || a.RecordingDigest == nil ||
			*a.RecordingSize < 12 || *a.RecordingSize > audio.MaxBytes || a.SubmittedAt == nil {
			return jobs.MarkNonRetryable(ErrRecordingInvalid)
		}
		deadline := time.UnixMilli(*a.SubmittedAt).Add(transcriptionLifetime)
		if !clock.Now().Before(deadline) {
			return jobs.MarkNonRetryable(errors.New("recording processing deadline passed"))
		}
		data, err := objects.Read(ctx, *a.RecordingKey, *a.RecordingETag, *a.RecordingSize)
		if errors.Is(err, recordings.ErrMissing) || errors.Is(err, recordings.ErrInvalid) {
			return jobs.MarkNonRetryable(err)
		}
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != *a.RecordingDigest {
			return jobs.MarkNonRetryable(ErrRecordingInvalid)
		}
		language := "auto"
		settings, err := st.Vaults().GetSettings(ctx, a.VaultID)
		if err != nil {
			return err
		}
		if settings != nil {
			language = settings.Language
		}
		if !clock.Now().Before(deadline) {
			return jobs.MarkNonRetryable(errors.New("recording processing deadline passed"))
		}
		if err := transitionRecording(ctx, st, a, "received", "transcribing"); err != nil {
			return err
		}
		asrCtx, cancel := context.WithTimeout(ctx, min(90*time.Second, deadline.Sub(clock.Now())))
		result, err := service.ProcessAndTranscribe(asrCtx, speech.TranscribeRequest{AudioData: data, Language: language})
		cancel()
		if err != nil {
			var retry interface{ RetryAt() time.Time }
			if errors.As(err, &retry) && retry.RetryAt().Before(deadline) {
				if resetErr := transitionRecording(ctx, st, a, "transcribing", "received"); resetErr != nil {
					return resetErr
				}
				return err
			}
			return jobs.MarkNonRetryable(err)
		}
		if strings.TrimSpace(result.Text) == "" {
			return jobs.MarkNonRetryable(speech.ErrEmptyAudio)
		}
		// Persist a completed provider call even if the worker began draining.
		commitCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		return st.WriteTx(commitCtx, func(tx *store.Store) error {
			if err := lockRecording(commitCtx, tx, a, "transcribing"); err != nil {
				return err
			}
			now, size := clock.Now().UnixMilli(), len(data)
			if err := tx.Attempts().AddTake(commitCtx, &repository.AttemptTake{AttemptID: a.ID, TakeNo: a.Takes + 1, AudioBytes: &size, DurationMS: &result.SpeechMS, Transcript: &result.Text, CreatedAt: now}); err != nil {
				return err
			}
			if err := tx.Attempts().UpdateAttemptTranscript(commitCtx, a.ID, result.Text, "{}", fmt.Sprintf(`{"speech_ms":%d}`, result.SpeechMS), now); err != nil {
				return err
			}
			if err := queue.EnqueueTx(commitCtx, tx.Jobs(), "evaluate_attempt", 0, map[string]string{"attempt_id": a.ID}, fmt.Sprintf("eval:%s:%d", a.ID, a.Rev), 0); err != nil {
				return err
			}
			return jobs.MarkDomainCommitted(commitCtx, tx.Jobs())
		})
	})
	runner.OnDead("transcribe_attempt", func(ctx context.Context, failed system.Job) {
		var job transcriptionJob
		if json.Unmarshal(failed.Payload, &job) != nil {
			return
		}
		_ = st.WriteTx(ctx, func(tx *store.Store) error {
			if err := jobs.CheckClaim(ctx, tx.Jobs()); err != nil {
				return err
			}
			return tx.Attempts().FailRecording(ctx, job.AttemptID, job.Revision)
		})
	})
}

func lockRecording(ctx context.Context, tx *store.Store, a *repository.Attempt, state string) error {
	if err := tx.Vaults().LockVault(ctx, a.VaultID); err != nil {
		return err
	}
	if err := jobs.CheckClaim(ctx, tx.Jobs()); err != nil {
		return err
	}
	current, err := tx.Attempts().GetAttemptByID(ctx, a.ID)
	if err == nil && (current == nil || current.Rev != a.Rev || current.PipelineState != state) {
		return ErrConflict
	}
	return err
}

func transitionRecording(ctx context.Context, st *store.Store, a *repository.Attempt, from, to string) error {
	return st.WriteTx(ctx, func(tx *store.Store) error {
		if err := lockRecording(ctx, tx, a, from); err != nil {
			return err
		}
		return tx.Attempts().TransitionRecording(ctx, a.ID, to)
	})
}
