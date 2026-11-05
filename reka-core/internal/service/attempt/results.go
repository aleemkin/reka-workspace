package attempt

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// GetStatus polls the shared database as well as local wake hints, so other replicas work.
func (s *Service) GetStatus(ctx context.Context, id string, timeout time.Duration) (*AttemptStatusResult, error) {
	if _, err := s.AuthorizeAttempt(ctx, id); err != nil {
		return nil, err
	}
	if timeout < 0 {
		return s.statusSnapshot(ctx, id)
	}
	if timeout == 0 {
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
			a, e := s.AuthorizeAttempt(ctx, id)
			if e != nil {
				return nil, e
			}
			transcript := ""
			if a.Transcript != nil {
				transcript = *a.Transcript
			}
			return &AttemptStatusResult{Status: "completed", PipelineState: a.PipelineState, Transcript: transcript, EvaluationID: ev.ID, Overall: ev.Overall, Rating: ev.Rating}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return s.statusSnapshot(ctx, id)
		case <-ticker.C:
		case <-ch:
			ch = nil
		}
	}
}

// statusSnapshot reads a nonblocking status without returning private worker errors.
func (s *Service) statusSnapshot(ctx context.Context, id string) (*AttemptStatusResult, error) {
	a, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &AttemptStatusResult{Status: "processing", PipelineState: a.PipelineState}
	if a.Transcript != nil {
		result.Transcript = *a.Transcript
	}
	ev, err := s.evalRepo.GetCurrentEvaluationByAttemptID(ctx, id)
	if err != nil {
		return nil, err
	}
	if ev != nil {
		result.Status, result.EvaluationID, result.Overall, result.Rating = "completed", ev.ID, ev.Overall, ev.Rating
		return result, nil
	}
	if a.PipelineState == "failed" {
		result.Status = "failed"
	}
	if a.Takes > 0 {
		jobState, blocked, err := s.attemptRepo.EvaluationJobState(ctx, id, a.Rev-1)
		if err != nil {
			return nil, err
		}
		if jobState == "dead" {
			result.Status = "failed"
		}
		if jobState == "queued" {
			result.BlockedReason = blocked
		}
	}
	return result, nil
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

// EvaluationDetails exposes the submitted evidence and schedule only after grading.
type EvaluationDetails struct {
	*practice.Evaluation
	Transcript string              `json:"transcript"`
	Rubric     json.RawMessage     `json:"rubric"`
	Review     *practice.ReviewLog `json:"review,omitempty"`
}

func (s *Service) GetEvaluationDetails(ctx context.Context, id string) (*EvaluationDetails, error) {
	ev, err := s.GetEvaluation(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	q, err := s.questionRepo.GetQuestionVersionByID(ctx, a.QuestionVersionID)
	if err != nil {
		return nil, err
	}
	review, err := s.reviewRepo.GetActiveReviewLogByAttemptID(ctx, id)
	if err != nil {
		return nil, err
	}
	transcript := ""
	if a.Transcript != nil {
		transcript = *a.Transcript
	}
	rubric := json.RawMessage("[]")
	if q != nil && q.Rubric != "" {
		if !json.Valid([]byte(q.Rubric)) {
			return nil, fmt.Errorf("invalid stored rubric")
		}
		rubric = json.RawMessage(q.Rubric)
	}
	return &EvaluationDetails{Evaluation: ev, Transcript: transcript, Rubric: rubric, Review: review}, nil
}
