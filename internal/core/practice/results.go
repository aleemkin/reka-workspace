package practice

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/core/identity"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
	"github.com/aleemkin/reka/internal/core/store/system"
)

// GetStatus polls the shared database as well as local wake hints, so other replicas work.
func (s *Submissions) GetStatus(ctx context.Context, id string, timeout time.Duration) (*AttemptStatusResult, error) {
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
	wake, unsubscribe := s.notifications.subscribe(id)
	defer unsubscribe()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		result, err := s.statusSnapshot(ctx, id)
		if err != nil {
			return nil, err
		}
		if result.Status == "completed" || result.Status == "failed" {
			return result, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return s.statusSnapshot(ctx, id)
		case <-ticker.C:
		case <-wake:
		}
	}
}

// statusSnapshot reads a nonblocking status without returning private worker errors.
func (s *Submissions) statusSnapshot(ctx context.Context, id string) (*AttemptStatusResult, error) {
	a, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &AttemptStatusResult{Status: "processing", PipelineState: a.PipelineState}
	if a.Transcript != nil {
		result.Transcript = *a.Transcript
	}
	ev, err := s.store.Evaluations().GetCurrentEvaluationByAttemptID(ctx, id)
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
		jobState, blocked, err := s.store.Attempts().EvaluationJobState(ctx, id, a.Rev-1)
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
func (s *Submissions) GetEvaluation(ctx context.Context, attemptID string) (*storepractice.Evaluation, error) {
	if _, err := s.AuthorizeAttempt(ctx, attemptID); err != nil {
		return nil, err
	}
	ev, err := s.store.Evaluations().GetCurrentEvaluationByAttemptID(ctx, attemptID)
	if err != nil || ev == nil {
		if err != nil {
			return nil, err
		}
		return nil, identity.ErrNotFound
	}
	return ev, nil
}

// FlagEvaluation records a learner dispute or issue with an evaluation.
func (s *Submissions) FlagEvaluation(ctx context.Context, evalID, reason string, note *string) (string, error) {
	attemptID, err := s.store.Evaluations().GetEvaluationAttemptID(ctx, evalID)
	if err != nil {
		return "", err
	}
	if attemptID == "" {
		return "", identity.ErrNotFound
	}
	if _, err := s.AuthorizeAttempt(ctx, attemptID); err != nil {
		return "", err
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
	if err := s.store.Flags().InsertFlag(ctx, item); err != nil {
		return "", fmt.Errorf("recording flag: %w", err)
	}
	return flagID, nil
}

// EvaluationDetails exposes the submitted evidence and schedule only after grading.
type EvaluationDetails struct {
	*storepractice.Evaluation
	Transcript string                   `json:"transcript"`
	SourcePath string                   `json:"source_path"`
	Rubric     json.RawMessage          `json:"rubric"`
	Review     *storepractice.ReviewLog `json:"review,omitempty"`
}

func (s *Submissions) GetEvaluationDetails(ctx context.Context, id string) (*EvaluationDetails, error) {
	ev, err := s.GetEvaluation(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := s.AuthorizeAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	q, err := s.store.Questions().GetQuestionVersionByID(ctx, a.QuestionVersionID)
	if err != nil {
		return nil, err
	}
	review, err := s.store.ReviewLogs().GetActiveReviewLogByAttemptID(ctx, id)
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
	var sourcePath string
	if err := s.store.Attempts().SQL().QueryRowContext(ctx, "SELECT path FROM notes WHERE id=$1", a.NoteID).Scan(&sourcePath); err != nil {
		return nil, err
	}
	return &EvaluationDetails{Evaluation: ev, Transcript: transcript, Rubric: rubric, Review: review, SourcePath: sourcePath}, nil
}
