// Package practice manages audio attempt submissions, long-polling status, and evaluations.
package practice

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

// AudioSubmitResult reports the outcome of submitting an audio take for transcription.
type AudioSubmitResult struct {
	AttemptID     string `json:"attempt_id"`
	PipelineState string `json:"pipeline_state"`
	Status        string `json:"status"`
}

// AttemptStatusResult conveys the processing pipeline status during polling.
type AttemptStatusResult struct {
	PipelineState string `json:"pipeline_state,omitempty"`
	Transcript    string `json:"transcript,omitempty"`
	Status        string `json:"status"`
	CanRerecord   bool   `json:"can_rerecord,omitempty"`
	BlockedReason string `json:"blocked_reason,omitempty"`
	EvaluationID  string `json:"evaluation_id,omitempty"`
	Overall       string `json:"overall,omitempty"`
	Rating        int    `json:"rating,omitempty"`
}

// Submissions coordinates audio file ingest, Whisper transcription calls, and evaluation jobs.
type Submissions struct {
	store         *store.Store
	notifications *Notifications
	recordings    RecordingStorage
	jobQueue      *jobs.JobQueue
	idGen         model.IDGen
	clock         model.Clock
	maxBytes      int64
	perTenant     int
}

// NewSubmissions initializes a new audio attempt submission manager.
func NewSubmissions(st *store.Store, recordings RecordingStorage, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock) *Submissions {
	if idGen == nil {
		idGen = model.NewULIDGen()
	}
	if clock == nil {
		clock = model.RealClock{}
	}
	return &Submissions{store: st, recordings: recordings, jobQueue: jobQueue, idGen: idGen, clock: clock, maxBytes: 32 << 20, perTenant: 1}
}

// ErrConflict indicates an attempt was already submitted, cancelled, or altered.
var ErrConflict = errors.New("attempt changed or already submitted")

// AuthorizeAttempt verifies the caller owns and has access to the specified attempt.
func (s *Submissions) AuthorizeAttempt(ctx context.Context, id string) (*repository.Attempt, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}
	a, err := s.store.Attempts().GetAttemptByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, identity.ErrNotFound
	}
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), a.VaultID); err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Submissions) SetUploadLimits(maxBytes int64, perTenant int) {
	s.maxBytes, s.perTenant = maxBytes, perTenant
}
