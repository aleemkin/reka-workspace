package sync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// RenameNote renames or moves a note within the vault, updating its path and preserving review history.
func (s *Service) RenameNote(ctx context.Context, vaultID, fromPath, toPath string) (*RenameResponse, error) {
	var result *RenameResponse
	err := s.withVaultWrite(ctx, vaultID, func(scoped *Service) error {
		var err error
		result, err = scoped.renameNote(ctx, vaultID, fromPath, toPath)
		return err
	})
	return result, err
}

func (s *Service) renameNote(ctx context.Context, vaultID, fromPath, toPath string) (*RenameResponse, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	now := s.clock.Now().UnixMilli()

	note, err := s.noteRepo.GetNoteByPath(ctx, vaultID, fromPath)
	if err == nil && note != nil {
		updated, err := s.noteRepo.RenameNote(ctx, vaultID, fromPath, toPath, now)
		if err != nil {
			return nil, fmt.Errorf("renaming note: %w", err)
		}
		return &RenameResponse{
			NoteID:   updated.ID,
			Path:     toPath,
			Relinked: false,
		}, nil
	}

	return nil, fmt.Errorf("note at %q not found", fromPath)
}

// DeleteNote soft-deletes a note by transitioning it to the archived state.
func (s *Service) DeleteNote(ctx context.Context, vaultID, path string) error {
	return s.withVaultWrite(ctx, vaultID, func(scoped *Service) error { return scoped.deleteNote(ctx, vaultID, path) })
}

func (s *Service) deleteNote(ctx context.Context, vaultID, path string) error {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return err
	}
	note, err := s.noteRepo.GetNoteByPath(ctx, vaultID, path)
	if err != nil || note == nil {
		return fmt.Errorf("note at %q not found", path)
	}

	now := s.clock.Now().UnixMilli()
	if err := s.noteRepo.ArchiveNote(ctx, note.ID, now); err != nil {
		return fmt.Errorf("archiving note: %w", err)
	}

	return nil
}

// PatchNote updates note metadata (importance, enrolled status, review marks, lifecycle).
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
	if err := s.noteRepo.UpsertNote(ctx, note); err != nil {
		return nil, fmt.Errorf("updating note: %w", err)
	}

	return note, nil
}

// GetNote retrieves a note by ID.
func (s *Service) GetNote(ctx context.Context, noteID string) (*knowledge.Note, error) {
	return s.AuthorizeNote(ctx, noteID)
}

// ListNotes returns notes in a vault with pagination and filtering.
func (s *Service) ListNotes(ctx context.Context, vaultID string, lifecycle string, enrolled *bool, limit int, cursor string) ([]knowledge.Note, string, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	return s.noteRepo.ListNotes(ctx, vaultID, lifecycle, enrolled, limit, cursor)
}

// AuthorizeNote resolves a child entity through its tenant-owned vault.
func (s *Service) AuthorizeNote(ctx context.Context, noteID string) (*knowledge.Note, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}
	note, err := s.noteRepo.GetNoteByID(ctx, noteID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if note == nil {
		return nil, identity.ErrNotFound
	}
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, note.VaultID); err != nil {
		return nil, err
	}
	return note, nil
}
