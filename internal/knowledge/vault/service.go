package vault

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/auth/identity"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
)

var ErrInvalidSettings = errors.New("invalid vault settings")

type Service struct {
	store *store.Store
	clock model.Clock
}

func NewService(st *store.Store, clock model.Clock) *Service {
	return &Service{store: st, clock: clock}
}

func (s *Service) UpsertVaultWithUser(ctx context.Context, id, userID, name string) error {
	if _, err := identity.Require(ctx); err != nil {
		return err
	}
	return s.store.WriteTx(ctx, func(tx *store.Store) error {
		scoped := *s
		scoped.store = tx
		return scoped.upsertVaultWithUser(ctx, id, userID, name)
	})
}

func (s *Service) upsertVaultWithUser(ctx context.Context, id, userID, name string) error {
	p, err := identity.Require(ctx)
	if err != nil {
		return err
	}
	if userID == "" || userID != p.UserID {
		return identity.ErrNotFound
	}
	if id == "" {
		return fmt.Errorf("vault id is required")
	}
	if name == "" {
		return fmt.Errorf("vault name is required")
	}

	now := s.clock.Now().UnixMilli()
	if err := s.store.Vaults().UpsertVaultWithUser(ctx, id, userID, name, now); err != nil {
		if errors.Is(err, vaultdb.ErrVaultNotFound) {
			return identity.ErrNotFound
		}
		return err
	}

	_, err = s.store.Vaults().GetSettings(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err != nil {
		defaultSettings := DefaultSettings(id)
		if err := s.store.Vaults().UpdateSettings(ctx, defaultSettings); err != nil {
			return fmt.Errorf("initializing default vault settings: %w", err)
		}
	}

	return nil
}

func (s *Service) ListVaults(ctx context.Context, userID string) ([]*vaultdb.Vault, error) {
	p, err := identity.Require(ctx)
	if err != nil {
		return nil, err
	}
	if userID != p.UserID {
		return nil, identity.ErrNotFound
	}
	return s.store.Vaults().ListVaultsByUserID(ctx, userID)
}

func (s *Service) AuthorizeVaultAccess(ctx context.Context, vaultID, userID string) error {
	p, err := identity.Require(ctx)
	if err != nil {
		return err
	}
	if userID != p.UserID {
		return identity.ErrNotFound
	}
	return identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID)
}

func (s *Service) GetVault(ctx context.Context, id string) (*vaultdb.Vault, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), id); err != nil {
		return nil, err
	}
	return s.store.Vaults().GetVault(ctx, id)
}

func (s *Service) GetSettings(ctx context.Context, vaultID string) (*vaultdb.VaultSettings, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	return s.store.Vaults().GetSettings(ctx, vaultID)
}

func (s *Service) UpdateSettings(ctx context.Context, vaultID string, patch SettingsPatch) (*vaultdb.VaultSettings, error) {
	var result *vaultdb.VaultSettings
	err := s.store.WriteTx(ctx, func(tx *store.Store) error {
		scoped := *s
		scoped.store = tx
		if _, err := identity.Require(ctx); err != nil {
			return err
		}
		if err := scoped.store.Vaults().LockVault(ctx, vaultID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return identity.ErrNotFound
			}
			return err
		}
		var err error
		result, err = scoped.updateSettings(ctx, vaultID, patch)
		return err
	})
	return result, err
}

func (s *Service) updateSettings(ctx context.Context, vaultID string, patch SettingsPatch) (*vaultdb.VaultSettings, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	current, err := s.store.Vaults().GetSettings(ctx, vaultID)
	if err != nil {
		return nil, fmt.Errorf("retrieving current settings: %w", err)
	}

	if err := patch.Apply(current); err != nil {
		return nil, err
	}

	if err := s.store.Vaults().UpdateSettings(ctx, current); err != nil {
		return nil, fmt.Errorf("updating settings: %w", err)
	}

	return current, nil
}
