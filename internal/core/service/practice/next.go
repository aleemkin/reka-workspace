package practice

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// GetNextItem queries and provisions the single next active practice question for a vault on demand.
func (s *Service) GetNextItem(ctx context.Context, vaultID string, noteIDs ...string) (*NextPracticeItemResponse, error) {
	return s.item(ctx, vaultID, true, noteIDs...)
}

// PendingItem observes the resumable question without selecting or counting a new one.
func (s *Service) PendingItem(ctx context.Context, vaultID string) (*NextPracticeItemResponse, error) {
	return s.item(ctx, vaultID, false)
}
func (s *Service) item(ctx context.Context, vaultID string, create bool, noteIDs ...string) (result *NextPracticeItemResponse, err error) {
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
		result, inner = scoped.nextInTx(ctx, vaultID, create, noteIDs...)
		return inner
	})
	return
}
func (s *Service) nextInTx(ctx context.Context, vaultID string, create bool, noteIDs ...string) (*NextPracticeItemResponse, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}

	nowMS := time.Now().UnixMilli()
	pending, err := s.attemptRepo.Pending(ctx, vaultID)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		title, note, valid, uploading, err := s.attemptRepo.PendingDetails(ctx, pending)
		if err != nil {
			return nil, err
		}
		if valid || uploading {
			qv, err := s.questionRepo.GetQuestionVersionByID(ctx, pending.QuestionVersionID)
			if err != nil {
				return nil, err
			}
			if qv == nil {
				return nil, fmt.Errorf("pending question missing")
			}
			seconds := 20
			if qv.EstAnswerSeconds != nil {
				seconds = *qv.EstAnswerSeconds
			}
			result := &NextPracticeItemResponse{AttemptID: pending.ID, ConceptID: pending.ConceptID, NoteID: pending.NoteID, QuestionVersionID: qv.ID, QuestionText: qv.QuestionText, ConceptTitle: title, NoteTitle: note, EstAnswerSeconds: seconds, FeedbackMode: pending.FeedbackMode, Uploading: uploading}
			summary, err := s.GetSummary(ctx, vaultID)
			if err != nil {
				return nil, err
			}
			result.Limits = *summary
			if len(noteIDs) > 0 && !slices.Contains(noteIDs, pending.NoteID) {
				result.ScopeConflict = true
			}
			return result, nil
		}
		if !create {
			return &NextPracticeItemResponse{Done: true}, nil
		}
		if err := s.attemptRepo.ResolvePending(ctx, pending.ID, "cancelled", nowMS); err != nil {
			return nil, err
		}
	}

	if !create {
		return &NextPracticeItemResponse{Done: true}, nil
	}
	filter := storepractice.CandidateFilter{
		VaultID:    vaultID,
		NoteIDs:    noteIDs,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000, // 30-minute cooldown
	}

	candidates, err := s.practiceRepo.LoadCandidates(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("loading candidates: %w", err)
	}

	reviewedToday, err := s.reviewedToday(ctx, vaultID)
	if err != nil {
		return nil, err
	}

	limits := ComputeQueueLimits(candidates, nowMS, reviewedToday)

	c := SelectTopCandidate(candidates, nowMS)
	if c == nil {
		return &NextPracticeItemResponse{Done: true, Limits: limits}, nil
	}

	qv, err := s.questionRepo.GetActiveQuestionVersionByConceptID(ctx, c.ConceptID)
	if err != nil {
		return nil, err
	}
	if qv == nil {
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
		NoteID:            c.NoteID,
		QuestionVersionID: qv.ID,
		QuestionText:      qv.QuestionText,
		ConceptTitle:      c.Title,
		NoteTitle:         c.NoteTitle,
		EstAnswerSeconds:  estSec,
		FeedbackMode:      feedbackMode,
		Limits:            limits,
	}, nil
}

var ErrBusy = errors.New("attempt is being uploaded")

// Skip resolves only the named pending attempt. Replays cannot skip its successor.
func (s *Service) Skip(ctx context.Context, vault, id string) error {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vault); err != nil {
		return err
	}
	return store.New(s.vaultRepo.DB()).WriteTx(ctx, func(tx store.TxStore) error {
		if err := tx.Vaults().LockVault(ctx, vault); err != nil {
			return err
		}
		a, err := tx.Attempts().GetAttemptByID(ctx, id)
		if err != nil {
			return err
		}
		if a == nil || a.VaultID != vault {
			return identity.ErrNotFound
		}
		if a.PipelineState == "skipped" {
			return nil
		}
		if a.PipelineState != "awaiting_input" {
			return ErrBusy
		}
		_, _, _, uploading, err := tx.Attempts().PendingDetails(ctx, a)
		if err != nil {
			return err
		}
		if uploading {
			return ErrBusy
		}
		return tx.Attempts().ResolvePending(ctx, id, "skipped", time.Now().UnixMilli())
	})
}
