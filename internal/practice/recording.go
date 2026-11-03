package practice

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
	"github.com/aleemkin/reka/internal/speech/recordings"
)

const uploadLifetime = 5 * time.Minute
const transcriptionLifetime = 30 * time.Minute

var (
	ErrRecordingInvalid = errors.New("invalid recording")
	ErrRecordingPending = errors.New("recording has not arrived")
	ErrUploadLimit      = errors.New("too many outstanding recording uploads")
)

type RecordingStorage interface {
	UploadURL(context.Context, string, int64, time.Duration) (string, error)
	Head(context.Context, string) (int64, string, error)
}

type UploadGrant struct {
	Key string `json:"key"`
	URL string `json:"url"`
}

func (s *Submissions) AuthorizeUpload(ctx context.Context, id string, size int64, digest string) (UploadGrant, error) {
	if s.recordings == nil {
		return UploadGrant{}, errors.New("recording storage unavailable")
	}
	bytes, err := hex.DecodeString(digest)
	if err != nil || len(bytes) != 32 || size < 12 || size > s.maxBytes {
		return UploadGrant{}, ErrRecordingInvalid
	}
	digest = strings.ToLower(digest)
	authorized, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return UploadGrant{}, err
	}
	var key string
	var expires int64
	err = s.store.WriteTx(ctx, func(tx *store.Store) error {
		tenant, err := tx.Vaults().GetVault(ctx, authorized.VaultID)
		if err != nil {
			return err
		}
		if tenant == nil || tenant.UserID == "" {
			return ErrConflict
		}
		attempts := tx.Attempts()
		if err := attempts.LockRecordingGrants(ctx, tenant.UserID); err != nil {
			return err
		}
		if err := tx.Vaults().LockVault(ctx, authorized.VaultID); err != nil {
			return err
		}
		a, err := attempts.GetAttemptByID(ctx, id)
		if err != nil {
			return err
		}
		if a == nil || a.PipelineState != "awaiting_input" || a.Rev != authorized.Rev {
			return ErrConflict
		}
		_, _, valid, err := attempts.PendingDetails(ctx, a)
		if err != nil {
			return err
		}
		if !valid {
			return ErrConflict
		}
		now := s.clock.Now()
		if a.RecordingKey != nil && a.RecordingExpiresAt != nil && *a.RecordingExpiresAt > now.UnixMilli() {
			if a.RecordingDigest == nil || *a.RecordingDigest != digest || a.RecordingSize == nil || *a.RecordingSize != size {
				return ErrUploadLimit
			}
			key, expires = *a.RecordingKey, *a.RecordingExpiresAt
			return nil
		}
		active, err := attempts.CountActiveRecordingGrants(ctx, tenant.UserID, now.UnixMilli())
		if err != nil {
			return err
		}
		if active >= s.perTenant {
			return ErrUploadLimit
		}
		key, expires = fmt.Sprintf("answers/%s/%d/%s", id, a.Rev, s.idGen.NewID()), now.Add(uploadLifetime).UnixMilli()
		return attempts.SaveRecordingGrant(ctx, id, key, digest, size, expires)
	})
	if err != nil {
		return UploadGrant{}, err
	}
	remaining := time.UnixMilli(expires).Sub(s.clock.Now())
	if remaining <= 0 {
		return UploadGrant{}, ErrUploadLimit
	}
	signed, err := s.recordings.UploadURL(ctx, key, size, remaining)
	return UploadGrant{Key: key, URL: signed}, err
}

func (s *Submissions) ConfirmUpload(ctx context.Context, id, key string) (*AudioSubmitResult, error) {
	a, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	if key == "" || a.RecordingKey == nil || key != *a.RecordingKey {
		return nil, ErrConflict
	}
	result := &AudioSubmitResult{AttemptID: id, PipelineState: a.PipelineState, Status: "processing"}
	if a.RecordingETag != nil {
		return result, nil
	}
	if s.recordings == nil || s.jobQueue == nil {
		return nil, errors.New("recording processing unavailable")
	}
	size, etag, err := s.recordings.Head(ctx, key)
	if err != nil {
		if errors.Is(err, recordings.ErrMissing) {
			return nil, ErrRecordingPending
		}
		return nil, err
	}
	if etag == "" || len(etag) > 128 || a.RecordingSize == nil || size != *a.RecordingSize || size > s.maxBytes {
		return nil, ErrRecordingInvalid
	}
	err = s.store.WriteTx(ctx, func(tx *store.Store) error {
		if err := tx.Vaults().LockVault(ctx, a.VaultID); err != nil {
			return err
		}
		attempts := tx.Attempts()
		current, err := attempts.GetAttemptByID(ctx, id)
		if err != nil {
			return err
		}
		if current == nil || current.RecordingKey == nil || *current.RecordingKey != key {
			return ErrConflict
		}
		if current.RecordingETag != nil {
			result.PipelineState = current.PipelineState
			return nil
		}
		if current.Rev != a.Rev || current.PipelineState != "awaiting_input" {
			return ErrConflict
		}
		_, _, valid, err := attempts.PendingDetails(ctx, current)
		if err != nil {
			return err
		}
		if !valid {
			return ErrConflict
		}
		now := s.clock.Now().UnixMilli()
		if err := attempts.ConfirmRecording(ctx, id, etag, now); err != nil {
			return err
		}
		result.PipelineState = "received"
		job := transcriptionJob{AttemptID: id, Revision: current.Rev + 1}
		return s.jobQueue.EnqueueTx(ctx, tx.Jobs(), "transcribe_attempt", jobs.TranscriptionQueue, job, job.key(), 0)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Submissions) RetryRecording(ctx context.Context, id string) error {
	attempt, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return err
	}
	return s.store.WriteTx(ctx, func(tx *store.Store) error {
		if err := tx.Vaults().LockVault(ctx, attempt.VaultID); err != nil {
			return err
		}
		attempts := tx.Attempts()
		pending, err := attempts.Pending(ctx, attempt.VaultID)
		if err != nil {
			return err
		}
		if pending != nil {
			if pending.ID == id {
				return nil
			}
			return ErrConflict
		}
		current, err := attempts.GetAttemptByID(ctx, id)
		if err != nil {
			return err
		}
		if current == nil || current.Rev != attempt.Rev {
			return ErrConflict
		}
		if current.PipelineState == "received" || current.PipelineState == "transcribing" {
			retry, err := s.recordingExpired(ctx, attempts, current)
			if err != nil {
				return err
			}
			if !retry {
				return ErrConflict
			}
		} else if current.PipelineState != "failed" || current.Error == nil || *current.Error != "recording_failed" {
			return ErrConflict
		}
		reset, err := attempts.ResetRecording(ctx, id, current.Rev)
		if err != nil {
			return err
		}
		if !reset {
			return ErrConflict
		}
		return nil
	})
}

func (s *Submissions) recordingExpired(ctx context.Context, repo *repository.AttemptRepo, a *repository.Attempt) (bool, error) {
	if a.SubmittedAt == nil || !s.clock.Now().Before(time.UnixMilli(*a.SubmittedAt).Add(transcriptionLifetime)) {
		return true, nil
	}
	job := transcriptionJob{AttemptID: a.ID, Revision: a.Rev}
	state, _, err := repo.JobState(ctx, job.key())
	return state == "dead", err
}
