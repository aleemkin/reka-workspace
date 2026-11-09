package practice

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

// GetNextItem retrieves the next pending or recommended practice item for a vault,
// creating a new attempt if none is currently awaiting response.
func (s *Service) GetNextItem(ctx context.Context, vaultID string, noteIDs ...string) (*NextPracticeItemResponse, error) {
	return s.item(ctx, vaultID, true, noteIDs...)
}

// PendingItem checks for any currently active or uploading practice attempt in the vault without creating a new one.
func (s *Service) PendingItem(ctx context.Context, vaultID string) (*NextPracticeItemResponse, error) {
	return s.item(ctx, vaultID, false)
}
func (s *Service) item(ctx context.Context, vaultID string, create bool, noteIDs ...string) (result *NextPracticeItemResponse, err error) {
	if err = identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	err = s.store.WriteTx(ctx, func(tx *store.Store) error {
		if err := tx.Vaults().LockVault(ctx, vaultID); err != nil {
			return err
		}
		scoped := *s
		scoped.store = tx
		var inner error
		result, inner = scoped.nextInTx(ctx, vaultID, create, noteIDs...)
		return inner
	})
	return
}
func (s *Service) nextInTx(ctx context.Context, vaultID string, create bool, noteIDs ...string) (*NextPracticeItemResponse, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}

	nowMS := time.Now().UnixMilli()
	pending, err := s.store.Attempts().Pending(ctx, vaultID)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		title, note, valid, err := s.store.Attempts().PendingDetails(ctx, pending)
		if err != nil {
			return nil, err
		}
		if valid {
			qv, err := s.store.Questions().GetQuestionVersionByID(ctx, pending.QuestionVersionID)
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
			result := &NextPracticeItemResponse{AttemptID: pending.ID, ConceptID: pending.ConceptID, NoteID: pending.NoteID, QuestionVersionID: qv.ID, QuestionText: qv.QuestionText, ConceptTitle: title, NoteTitle: note, EstAnswerSeconds: seconds, FeedbackMode: pending.FeedbackMode}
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
		if err := s.store.Attempts().ResolvePending(ctx, pending.ID, "cancelled", nowMS); err != nil {
			return nil, err
		}
	}

	if !create {
		return &NextPracticeItemResponse{Done: true}, nil
	}
	filter := repository.CandidateFilter{
		VaultID:    vaultID,
		NoteIDs:    noteIDs,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000,
	}

	candidates, err := s.store.Practice().LoadCandidates(ctx, filter)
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

	qv, err := s.store.Questions().GetActiveQuestionVersionByConceptID(ctx, c.ConceptID)
	if err != nil {
		return nil, err
	}
	if qv == nil {
		return &NextPracticeItemResponse{Done: true, Limits: limits}, nil
	}
	if err := s.store.Questions().IncrementTimesAsked(ctx, qv.ID, nowMS); err != nil {
		return nil, err
	}

	feedbackMode := "deferred"
	if settings, _ := s.store.Vaults().GetSettings(ctx, vaultID); settings != nil && settings.DefaultFeedbackMode != "" {
		feedbackMode = settings.DefaultFeedbackMode
	}

	attemptID := model.NewULIDGen().NewID()
	attempt := &repository.Attempt{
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

	if err := s.store.Attempts().InsertAttempt(ctx, attempt); err != nil {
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

var ErrBusy = errors.New("attempt is no longer awaiting input")

func (s *Service) Skip(ctx context.Context, vault, id string) error {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vault); err != nil {
		return err
	}
	return s.store.WriteTx(ctx, func(tx *store.Store) error {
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
		return tx.Attempts().ResolvePending(ctx, id, "skipped", time.Now().UnixMilli())
	})
}
