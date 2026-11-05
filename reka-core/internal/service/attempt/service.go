// Package attempt orchestrates audio attempt submissions, Whisper ASR processing,
// status long-polling, and evaluation dispute flagging.
package attempt

import (
	"context"
	"errors"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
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

// Service orchestrates spoken audio answer processing, ASR transcription,
// live attempt polling, and evaluation auditing.
type Service struct {
	speechService *speech.Service
	attemptRepo   *practice.AttemptRepo
	questionRepo  *curriculum.QuestionRepo
	reviewRepo    *practice.ReviewLogRepo
	evalRepo      *practice.EvaluationRepo
	flagRepo      *system.FlagRepo
	broadcaster   *Broadcaster
	jobQueue      *jobs.JobQueue
	idGen         model.IDGen
	clock         model.Clock
}

// Storage defines the persistence methods required by the attempt service.
type Storage interface {
	// Attempts returns the practice attempt repository.
	Attempts() *practice.AttemptRepo

	// Evaluations returns the evaluation repository.
	Evaluations() *practice.EvaluationRepo

	// Flags returns the review flag and dispute repository.
	Flags() *system.FlagRepo
}

// NewFromStore constructs an attempt Service from a unified Store.
func NewFromStore(
	speechService *speech.Service,
	st Storage,
	broadcaster *Broadcaster,
	jobQueue *jobs.JobQueue,
	idGen model.IDGen,
	clock model.Clock,
) *Service {
	return NewService(speechService, st.Attempts(), st.Evaluations(), st.Flags(), broadcaster, jobQueue, idGen, clock)
}

// NewService creates a new Service instance from individual components.
func NewService(
	speechService *speech.Service,
	attemptRepo *practice.AttemptRepo,
	evalRepo *practice.EvaluationRepo,
	flagRepo *system.FlagRepo,
	broadcaster *Broadcaster,
	jobQueue *jobs.JobQueue,
	idGen model.IDGen,
	clock model.Clock,
) *Service {
	if idGen == nil {
		idGen = model.NewULIDGen()
	}
	if clock == nil {
		clock = model.RealClock{}
	}
	if broadcaster == nil {
		broadcaster = NewBroadcaster()
	}
	service := &Service{
		speechService: speechService,
		attemptRepo:   attemptRepo,
		evalRepo:      evalRepo,
		flagRepo:      flagRepo,
		broadcaster:   broadcaster,
		jobQueue:      jobQueue,
		idGen:         idGen,
		clock:         clock,
	}
	if attemptRepo != nil {
		service.questionRepo = curriculum.NewQuestionRepo(attemptRepo.DB())
		service.reviewRepo = practice.NewReviewLogRepo(attemptRepo.DB())
	}
	return service
}

// SubmitAudio processes an uploaded audio take, performs Whisper ASR transcription,
// records the take, updates the attempt, and kicks off evaluation.
// All evaluation work is submitted transactionally to the durable job queue.
var ErrConflict = errors.New("attempt changed or already submitted")

// AuthorizeAttempt checks ownership before any body consumption or provider work.
func (s *Service) AuthorizeAttempt(ctx context.Context, id string) (*practice.Attempt, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}
	if s.attemptRepo == nil {
		return nil, identity.ErrNotFound
	}
	a, err := s.attemptRepo.GetAttemptByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, identity.ErrNotFound
	}
	if err := identity.AuthorizeVault(ctx, knowledge.NewVaultRepo(s.attemptRepo.DB()), a.VaultID); err != nil {
		return nil, err
	}
	return a, nil
}
