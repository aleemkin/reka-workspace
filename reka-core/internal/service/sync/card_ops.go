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

	card, err := s.cardRepo.GetCardByPath(ctx, vaultID, fromPath)
	if err == nil && card != nil {
		updated, err := s.cardRepo.RenameCard(ctx, vaultID, fromPath, toPath, now)
		if err != nil {
			return nil, fmt.Errorf("renaming card: %w", err)
		}
		return &RenameResponse{
			CardID:   updated.ID,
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
	card, err := s.cardRepo.GetCardByPath(ctx, vaultID, path)
	if err != nil || card == nil {
		return fmt.Errorf("note at %q not found", path)
	}

	now := s.clock.Now().UnixMilli()
	if err := s.cardRepo.ArchiveCard(ctx, card.ID, now); err != nil {
		return fmt.Errorf("archiving card: %w", err)
	}

	return nil
}

// PatchCard updates card metadata (importance, enrolled status, review marks, lifecycle).
func (s *Service) PatchCard(ctx context.Context, cardID string, patch CardPatch) (*knowledge.Card, error) {
	card, err := s.AuthorizeCard(ctx, cardID)
	if err != nil {
		return nil, err
	}
	var result *knowledge.Card
	err = s.withVaultWrite(ctx, card.VaultID, func(scoped *Service) error {
		var err error
		result, err = scoped.patchCard(ctx, cardID, patch)
		return err
	})
	return result, err
}

func (s *Service) patchCard(ctx context.Context, cardID string, patch CardPatch) (*knowledge.Card, error) {
	card, err := s.AuthorizeCard(ctx, cardID)
	if err != nil {
		return nil, err
	}

	now := s.clock.Now().UnixMilli()

	if patch.Importance != nil {
		card.Importance = *patch.Importance
	}
	if patch.Enrolled != nil {
		card.Enrolled = *patch.Enrolled
	}
	if patch.MarkedForReview != nil {
		if *patch.MarkedForReview {
			card.MarkedForReviewAt = &now
		} else {
			card.MarkedForReviewAt = nil
		}
	}
	if patch.Lifecycle != nil {
		card.Lifecycle = *patch.Lifecycle
		if *patch.Lifecycle == string(model.LifecycleArchived) {
			card.ArchivedAt = &now
		} else {
			card.ArchivedAt = nil
		}
	}

	card.UpdatedAt = now
	if err := s.cardRepo.UpsertCard(ctx, card); err != nil {
		return nil, fmt.Errorf("updating card: %w", err)
	}

	return card, nil
}

// GetCard retrieves a card by ID.
func (s *Service) GetCard(ctx context.Context, cardID string) (*knowledge.Card, error) {
	return s.AuthorizeCard(ctx, cardID)
}

// ListCards returns cards in a vault with pagination and filtering.
func (s *Service) ListCards(ctx context.Context, vaultID string, lifecycle string, enrolled *bool, limit int, cursor string) ([]knowledge.Card, string, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	return s.cardRepo.ListCards(ctx, vaultID, lifecycle, enrolled, limit, cursor)
}

// GetNote retrieves a note by ID (domain-aligned alias for GetCard).
func (s *Service) GetNote(ctx context.Context, noteID string) (*knowledge.Note, error) {
	return s.GetCard(ctx, noteID)
}

// ListNotes returns notes in a vault with pagination and filtering (domain-aligned alias for ListCards).
func (s *Service) ListNotes(ctx context.Context, vaultID string, lifecycle string, enrolled *bool, limit int, cursor string) ([]knowledge.Note, string, error) {
	return s.ListCards(ctx, vaultID, lifecycle, enrolled, limit, cursor)
}

// AuthorizeCard resolves a child entity through its tenant-owned vault.
func (s *Service) AuthorizeCard(ctx context.Context, cardID string) (*knowledge.Card, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}
	card, err := s.cardRepo.GetCardByID(ctx, cardID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if card == nil {
		return nil, identity.ErrNotFound
	}
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, card.VaultID); err != nil {
		return nil, err
	}
	return card, nil
}
