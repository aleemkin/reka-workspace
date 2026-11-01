package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

func (s *Service) PatchNote(ctx context.Context, noteID string, patch NotePatch) (*knowledge.Note, error) {
	note, err := s.AuthorizeNote(ctx, noteID)
	if err != nil {
		return nil, err
	}
	var result *knowledge.Note
	err = s.withVaultWrite(ctx, note.VaultID, func(scoped *Service) error {
		var err error
		result, err = scoped.patchNote(ctx, noteID, patch)
		return err
	})
	return result, err
}

func (s *Service) patchNote(ctx context.Context, noteID string, patch NotePatch) (*knowledge.Note, error) {
	note, err := s.AuthorizeNote(ctx, noteID)
	if err != nil {
		return nil, err
	}

	now := s.clock.Now().UnixMilli()

	if patch.Importance != nil {
		note.Importance = *patch.Importance
	}
	if patch.Enrolled != nil {
		note.Enrolled = *patch.Enrolled
	}
	if patch.MarkedForReview != nil {
		if *patch.MarkedForReview {
			note.MarkedForReviewAt = &now
		} else {
			note.MarkedForReviewAt = nil
		}
	}
	if patch.Lifecycle != nil {
		note.Lifecycle = *patch.Lifecycle
		if *patch.Lifecycle == string(model.LifecycleArchived) {
			note.ArchivedAt = &now
		} else {
			note.ArchivedAt = nil
		}
	}

	note.UpdatedAt = now
	if err := s.store.Notes().UpsertNote(ctx, note); err != nil {
		return nil, fmt.Errorf("updating note: %w", err)
	}

	return note, nil
}

func (s *Service) ListNotes(ctx context.Context, vaultID string, lifecycle string, enrolled *bool, limit int, cursor string) ([]knowledge.Note, string, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	return s.store.Notes().ListNotes(ctx, vaultID, lifecycle, enrolled, limit, cursor)
}

func (s *Service) AuthorizeNote(ctx context.Context, noteID string) (*knowledge.Note, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}
	note, err := s.store.Notes().GetNoteByID(ctx, noteID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if note == nil {
		return nil, identity.ErrNotFound
	}
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), note.VaultID); err != nil {
		return nil, err
	}
	return note, nil
}

var ErrExtractionNotFailed = errors.New("extraction has not failed")

func (s *Service) RetryExtraction(ctx context.Context, noteID string) error {
	note, err := s.AuthorizeNote(ctx, noteID)
	if err != nil {
		return err
	}
	return s.withVaultWrite(ctx, note.VaultID, func(scoped *Service) error {
		if scoped.jobQueue == nil {
			return errors.New("durable processing unavailable")
		}
		revisionID, ok, err := scoped.store.Notes().RetryFailedExtraction(ctx, noteID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrExtractionNotFailed
		}
		payload := extract.Job{NoteID: noteID, RevisionID: revisionID, VaultID: note.VaultID}
		return scoped.jobQueue.EnqueueTx(jobs.UserRequested(ctx), scoped.store.Jobs(), "extract_note", model.JobPriorityBackground, payload, fmt.Sprintf("extract:%s:%s", noteID, revisionID), 0)
	})
}
