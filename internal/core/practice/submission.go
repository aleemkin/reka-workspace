package practice

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/store"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// AudioSubmitResult holds the immediate result of an audio take submission.
type AudioSubmitResult struct {
	AttemptID  string `json:"attempt_id"`
	Transcript string `json:"transcript"`
	Status     string `json:"status"`
}

// AttemptStatusResult represents the current evaluation status of an attempt.
type AttemptStatusResult struct {
	PipelineState string `json:"pipeline_state,omitempty"`
	Transcript    string `json:"transcript,omitempty"`
	Status        string `json:"status"`
	BlockedReason string `json:"blocked_reason,omitempty"`
	EvaluationID  string `json:"evaluation_id,omitempty"`
	Overall       string `json:"overall,omitempty"`
	Rating        int    `json:"rating,omitempty"`
}

// Submissions orchestrates spoken audio answer processing, ASR transcription,
// live attempt polling, and evaluation auditing.
type Submissions struct {
	store         *store.Store
	notifications *Notifications
	speechService *speech.Service
	jobQueue      *jobs.JobQueue
	idGen         model.IDGen
	clock         model.Clock
}

// NewSubmissions constructs answer submission and result operations.
func NewSubmissions(st *store.Store, speechService *speech.Service, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock) *Submissions {
	if idGen == nil {
		idGen = model.NewULIDGen()
	}
	if clock == nil {
		clock = model.RealClock{}
	}
	return &Submissions{store: st, speechService: speechService, jobQueue: jobQueue, idGen: idGen, clock: clock}
}

// SubmitAudio processes an uploaded audio take, performs Whisper ASR transcription,
// records the take, updates the attempt, and kicks off evaluation.
// All evaluation work is submitted transactionally to the durable job queue.
var ErrConflict = errors.New("attempt changed or already submitted")

// AuthorizeAttempt checks ownership before any body consumption or provider work.
func (s *Submissions) AuthorizeAttempt(ctx context.Context, id string) (*storepractice.Attempt, error) {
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
