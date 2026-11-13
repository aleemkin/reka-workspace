package practice

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// GetNextItem queries and provisions the single next active practice question for a vault on demand.
func (s *Service) GetNextItem(ctx context.Context, vaultID string, noteIDs ...string) (*NextPracticeItemResponse, error) {
	return s.GetNextConceptItem(ctx, vaultID, "", noteIDs...)
}
func (s *Service) GetNextConceptItem(ctx context.Context, vaultID, conceptID string, noteIDs ...string) (result *NextPracticeItemResponse, err error) {
	if err = identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	err = store.New(s.vaultRepo.DB()).WriteTx(ctx, func(tx store.TxStore) error {
		if err := tx.Vaults().LockVault(ctx, vaultID); err != nil {
			return err
		}
		scoped := *s
		scoped.practiceRepo = tx.Practice()
		scoped.questionRepo = tx.Questions()
		scoped.attemptRepo = tx.Attempts()
		scoped.vaultRepo = tx.Vaults()
		scoped.reviewRepo = tx.ReviewLogs()
		var inner error
		result, inner = scoped.nextInTx(ctx, vaultID, conceptID, noteIDs...)
		return inner
	})
	return
}
func (s *Service) nextInTx(ctx context.Context, vaultID, conceptID string, noteIDs ...string) (*NextPracticeItemResponse, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}

	nowMS := time.Now().UnixMilli()
	filter := storepractice.CandidateFilter{
		VaultID:    vaultID,
		ConceptID:  conceptID,
		NoteIDs:    noteIDs,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000, // 30-minute cooldown
	}

	candidates, err := s.practiceRepo.LoadCandidates(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("loading candidates: %w", err)
	}

	var reviewedToday int
	if s.reviewRepo != nil {
		now := time.Now()
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		reviewedToday, _ = s.reviewRepo.CountReviewsSince(ctx, vaultID, startOfDay.UnixMilli())
	}

	limits := ComputeQueueLimits(candidates, nowMS, reviewedToday)

	c := SelectTopCandidate(candidates, nowMS)
	if c == nil {
		return &NextPracticeItemResponse{Done: true, Limits: limits}, nil
	}

	qv, err := s.questionRepo.GetActiveQuestionVersionByConceptID(ctx, c.ConceptID)
	if err != nil || qv == nil {
		return &NextPracticeItemResponse{Done: true, Limits: limits}, nil
	}
	if err := s.questionRepo.IncrementTimesAsked(ctx, qv.ID, nowMS); err != nil {
		return nil, err
	}

	feedbackMode := "deferred"
	if settings, _ := s.vaultRepo.GetSettings(ctx, vaultID); settings != nil && settings.DefaultFeedbackMode != "" {
		feedbackMode = settings.DefaultFeedbackMode
	}

	attemptID := model.NewULIDGen().NewID()
	attempt := &storepractice.Attempt{
		ID:                attemptID,
		VaultID:           vaultID,
		ConceptID:         c.ConceptID,
		QuestionVersionID: qv.ID,
		NoteID:            c.NoteID,
		InputMode:         "voice",
		FeedbackMode:      feedbackMode,
		PipelineState:     "awaiting_input",
		Rev:               1,
		CreatedAt:         nowMS,
	}

	if err := s.attemptRepo.InsertAttempt(ctx, attempt); err != nil {
		return nil, fmt.Errorf("creating attempt: %w", err)
	}

	estSec := 20
	if qv.EstAnswerSeconds != nil && *qv.EstAnswerSeconds > 0 {
		estSec = *qv.EstAnswerSeconds
	}

	return &NextPracticeItemResponse{
		Done:              false,
		AttemptID:         attemptID,
		ConceptID:         c.ConceptID,
		QuestionVersionID: qv.ID,
		QuestionText:      qv.QuestionText,
		ConceptTitle:      c.Title,
		NoteTitle:         c.NoteTitle,
		EstAnswerSeconds:  estSec,
		FeedbackMode:      feedbackMode,
		Limits:            limits,
	}, nil
}

// FinishSession completes the practice session lifecycle (a clean no-op in stateless mode).
func (s *Service) FinishSession(ctx context.Context, vaultID string) error {
	return identity.AuthorizeVault(ctx, s.vaultRepo, vaultID)
}
