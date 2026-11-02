// Package attempt orchestrates audio attempt submissions, Whisper ASR processing,
// status long-polling, and evaluation dispute flagging.
package attempt

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/aleemkin/reka-commerce/coordination"
	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-platform/telemetry"
	"log/slog"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/speech"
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
	return &Service{
		speechService: speechService,
		attemptRepo:   attemptRepo,
		evalRepo:      evalRepo,
		flagRepo:      flagRepo,
		broadcaster:   broadcaster,
		jobQueue:      jobQueue,
		idGen:         idGen,
		clock:         clock,
	}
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

// GetStatus polls the shared database as well as local wake hints, so other replicas work.
func (s *Service) GetStatus(ctx context.Context, id string, timeout time.Duration) (*AttemptStatusResult, error) {
	if _, err := s.AuthorizeAttempt(ctx, id); err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	ch, unsubscribe := s.broadcaster.Subscribe(id)
	defer unsubscribe()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		ev, err := s.evalRepo.GetCurrentEvaluationByAttemptID(ctx, id)
		if err != nil {
			return nil, err
		}
		if ev != nil {
			return &AttemptStatusResult{Status: "completed", EvaluationID: ev.ID, Overall: ev.Overall, Rating: ev.Rating}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			reason := ""
			_ = db.Bind(s.attemptRepo.DB().Reader()).QueryRowContext(ctx, `SELECT blocked_reason FROM jobs WHERE kind='evaluate_attempt' AND payload LIKE ? AND status='queued' ORDER BY created_at DESC LIMIT 1`, "%"+id+"%").Scan(&reason)
			return &AttemptStatusResult{Status: "processing", BlockedReason: reason}, nil
		case <-ticker.C:
		case <-ch:
			ch = nil
		}
	}
}

// GetEvaluation retrieves the active evaluation record for an attempt.
func (s *Service) GetEvaluation(ctx context.Context, attemptID string) (*practice.Evaluation, error) {
	if _, err := s.AuthorizeAttempt(ctx, attemptID); err != nil {
		return nil, err
	}
	if s.evalRepo == nil {
		return nil, fmt.Errorf("evaluation repository unavailable")
	}
	ev, err := s.evalRepo.GetCurrentEvaluationByAttemptID(ctx, attemptID)
	if err != nil || ev == nil {
		if err != nil {
			return nil, err
		}
		return nil, identity.ErrNotFound
	}
	return ev, nil
}

// FlagEvaluation records a learner dispute or issue with an evaluation.
func (s *Service) FlagEvaluation(ctx context.Context, evalID, reason string, note *string) (string, error) {
	attemptID, err := s.evalRepo.GetEvaluationAttemptID(ctx, evalID)
	if err != nil {
		return "", err
	}
	if attemptID == "" {
		return "", identity.ErrNotFound
	}
	if _, err := s.AuthorizeAttempt(ctx, attemptID); err != nil {
		return "", err
	}
	if s.flagRepo == nil {
		return "", fmt.Errorf("flag repository unavailable")
	}
	if reason == "" {
		reason = "other"
	}
	flagID := s.idGen.NewID()
	item := &system.FlaggedItem{
		ID:        flagID,
		AttemptID: &attemptID,
		Reason:    reason,
		Note:      note,
		Status:    "open",
		CreatedAt: s.clock.Now().UnixMilli(),
	}
	if err := s.flagRepo.InsertFlag(ctx, item); err != nil {
		return "", fmt.Errorf("recording flag: %w", err)
	}
	return flagID, nil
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
