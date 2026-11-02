package sync

import (
	"context"
	"fmt"
	"github.com/aleemkin/reka-core/internal/identity"

	"github.com/aleemkin/reka-core/internal/domain/model"
)

// SyncManifest compares client note hashes with the server database to determine
// which files must be uploaded or archived.
func (s *Service) SyncManifest(ctx context.Context, vaultID string, req ManifestRequest) (*ManifestResponse, error) {
	var result *ManifestResponse
	err := s.withVaultWrite(ctx, vaultID, func(scoped *Service) error {
		var err error
		result, err = scoped.syncManifest(ctx, vaultID, req)
		return err
	})
	return result, err
}

func (s *Service) syncManifest(ctx context.Context, vaultID string, req ManifestRequest) (*ManifestResponse, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	// Verify vault exists
	if _, err := s.vaultRepo.GetVault(ctx, vaultID); err != nil {
		return nil, fmt.Errorf("vault not found: %w", err)
	}

	resp := &ManifestResponse{
		NeedUpload:        make([]string, 0),
		EnrollmentChanged: make([]string, 0),
		MissingOnClient:   make([]string, 0),
	}

	manifestPaths := make([]string, 0, len(req.Notes))
	now := s.clock.Now().UnixMilli()

	for _, n := range req.Notes {
		manifestPaths = append(manifestPaths, n.Path)

		card, err := s.cardRepo.GetCardByPath(ctx, vaultID, n.Path)
		if err != nil || card == nil {
			// Card does not exist on server
			resp.NeedUpload = append(resp.NeedUpload, n.Path)
			continue
		}

		if card.Lifecycle == string(model.LifecycleArchived) {
			resp.NeedUpload = append(resp.NeedUpload, n.Path)
			continue
		}

		// Check enrollment difference
		if card.Enrolled != n.Enrolled {
			resp.EnrollmentChanged = append(resp.EnrollmentChanged, n.Path)
			card.Enrolled = n.Enrolled
			card.UpdatedAt = now
			if err := s.cardRepo.UpsertCard(ctx, card); err != nil {
				return nil, fmt.Errorf("updating enrollment: %w", err)
			}
		}

		// Check latest revision raw hash
		rev, err := s.cardRepo.GetLatestRevision(ctx, card.ID)
		if err != nil || rev == nil || rev.RawHash != n.RawHash {
			resp.NeedUpload = append(resp.NeedUpload, n.Path)
		} else {
			resp.Unchanged++
		}
	}

	// If full sync, archive any active cards not in the manifest
	if req.Full {
		archivedCount, err := s.cardRepo.ArchiveCardsNotInList(ctx, vaultID, manifestPaths, now)
		if err != nil {
			return nil, fmt.Errorf("archiving absent cards: %w", err)
		}
		if archivedCount > 0 {
			s.logger.Info("archived absent cards during full sync", "vault_id", vaultID, "count", archivedCount)
		}
	}

	return resp, nil
}
