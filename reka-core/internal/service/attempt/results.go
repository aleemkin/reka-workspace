package attempt

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
)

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
