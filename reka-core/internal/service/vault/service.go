// Package vault coordinates vault lifecycle, learning settings, and per-vault write serialization.
package vault

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

var ErrInvalidSettings = errors.New("invalid vault settings")

// Service manages knowledge vault registration, settings initialization,
// and parameter configuration (FSRS parameters, retention goals, study pacing).
type Service struct {
	vaultRepo *knowledge.VaultRepo
	clock     model.Clock
}

// NewService creates a new Service instance.
func NewService(vaultRepo *knowledge.VaultRepo, clock model.Clock) *Service {
	return &Service{
		vaultRepo: vaultRepo,
		clock:     clock,
	}
}

// UpsertVaultWithUser creates or updates a knowledge vault entry owned by a specific user.
func (s *Service) UpsertVaultWithUser(ctx context.Context, id, userID, name string) error {
	if _, err := identity.Require(ctx); err != nil {
		return err
	}
	return s.vaultRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		scoped := *s
		scoped.vaultRepo = s.vaultRepo.WithTx(tx)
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
	if err := s.vaultRepo.UpsertVaultWithUser(ctx, id, userID, name, now); err != nil {
		if errors.Is(err, knowledge.ErrVaultNotFound) {
			return identity.ErrNotFound
		}
		return err
	}

	// Ensure default settings exist if none are present
	_, err = s.vaultRepo.GetSettings(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err != nil {
		defaultSettings := knowledge.VaultSettings{
			VaultID:             id,
			ModelMode:           "balanced",
			DesiredRetention:    0.90,
			NewConceptsPerDay:   10,
			NewEveryNReviews:    3,
			ConceptCooldownMin:  10,
			RelearnDelayMin:     10,
			MaxIntervalDays:     365,
			AllowPracticeAhead:  true,
			DayStartHour:        4,
			Timezone:            "UTC",
			Language:            "auto",
			DefaultFeedbackMode: "deferred",
			FsrsVersion:         "fsrs6",
			FsrsParams:          "",
			Extra:               "{}",
		}
		if err := s.vaultRepo.UpdateSettings(ctx, &defaultSettings); err != nil {
			return fmt.Errorf("initializing default vault settings: %w", err)
		}
	}

	return nil
}

// UpsertVault creates or updates a knowledge vault for the authenticated principal.
func (s *Service) UpsertVault(ctx context.Context, id, name string) error {
	p, err := identity.Require(ctx)
	if err != nil {
		return err
	}
	return s.UpsertVaultWithUser(ctx, id, p.UserID, name)
}

// ListVaults retrieves all vaults owned by a user.
func (s *Service) ListVaults(ctx context.Context, userID string) ([]*knowledge.Vault, error) {
	p, err := identity.Require(ctx)
	if err != nil {
		return nil, err
	}
	if userID != p.UserID {
		return nil, identity.ErrNotFound
	}
	return s.vaultRepo.ListVaultsByUserID(ctx, userID)
}

// AuthorizeVaultAccess verifies that a vault exists and is owned by the specified user.
func (s *Service) AuthorizeVaultAccess(ctx context.Context, vaultID, userID string) error {
	p, err := identity.Require(ctx)
	if err != nil {
		return err
	}
	if userID != p.UserID {
		return identity.ErrNotFound
	}
	return identity.AuthorizeVault(ctx, s.vaultRepo, vaultID)
}

// GetVault retrieves a vault by its ID.
func (s *Service) GetVault(ctx context.Context, id string) (*knowledge.Vault, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, id); err != nil {
		return nil, err
	}
	return s.vaultRepo.GetVault(ctx, id)
}

// GetSettings retrieves vault settings.
func (s *Service) GetSettings(ctx context.Context, vaultID string) (*knowledge.VaultSettings, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	return s.vaultRepo.GetSettings(ctx, vaultID)
}

// UpdateSettings patches the settings for a vault with range validations.
func (s *Service) UpdateSettings(ctx context.Context, vaultID string, patch SettingsPatch) (*knowledge.VaultSettings, error) {
	var result *knowledge.VaultSettings
	err := s.vaultRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		scoped := *s
		scoped.vaultRepo = s.vaultRepo.WithTx(tx)
		if _, err := identity.Require(ctx); err != nil {
			return err
		}
		if err := scoped.vaultRepo.LockVault(ctx, vaultID); err != nil {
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

func (s *Service) updateSettings(ctx context.Context, vaultID string, patch SettingsPatch) (*knowledge.VaultSettings, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	current, err := s.vaultRepo.GetSettings(ctx, vaultID)
	if err != nil {
		return nil, fmt.Errorf("retrieving current settings: %w", err)
	}

	if patch.ModelMode != nil {
		switch *patch.ModelMode {
		case "starter", "balanced", "flagship":
			current.ModelMode = *patch.ModelMode
		default:
			return nil, fmt.Errorf("%w: model_mode must be starter, balanced, or flagship", ErrInvalidSettings)
		}
	}
	if patch.DesiredRetention != nil {
		val := *patch.DesiredRetention
		if val < 0.70 || val > 0.97 {
			return nil, fmt.Errorf("%w: desired_retention must be between 0.70 and 0.97", ErrInvalidSettings)
		}
		current.DesiredRetention = val
	}
	if patch.NewConceptsPerDay != nil {
		if *patch.NewConceptsPerDay < 0 {
			return nil, fmt.Errorf("%w: new_concepts_per_day must be >= 0", ErrInvalidSettings)
		}
		current.NewConceptsPerDay = *patch.NewConceptsPerDay
	}
	if patch.NewEveryNReviews != nil {
		if *patch.NewEveryNReviews < 1 {
			return nil, fmt.Errorf("%w: new_every_n_reviews must be >= 1", ErrInvalidSettings)
		}
		current.NewEveryNReviews = *patch.NewEveryNReviews
	}
	if patch.ConceptCooldownMin != nil {
		current.ConceptCooldownMin = *patch.ConceptCooldownMin
	}
	if patch.RelearnDelayMin != nil {
		current.RelearnDelayMin = *patch.RelearnDelayMin
	}
	if patch.MaxIntervalDays != nil {
		if *patch.MaxIntervalDays < 1 {
			return nil, fmt.Errorf("%w: max_interval_days must be >= 1", ErrInvalidSettings)
		}
		current.MaxIntervalDays = *patch.MaxIntervalDays
	}
	if patch.AllowPracticeAhead != nil {
		current.AllowPracticeAhead = *patch.AllowPracticeAhead
	}
	if patch.DayStartHour != nil {
		if *patch.DayStartHour < 0 || *patch.DayStartHour > 23 {
			return nil, fmt.Errorf("%w: day_start_hour must be between 0 and 23", ErrInvalidSettings)
		}
		current.DayStartHour = *patch.DayStartHour
	}
	if patch.Timezone != nil {
		current.Timezone = *patch.Timezone
	}
	if patch.Language != nil {
		current.Language = *patch.Language
	}
	if patch.DefaultFeedbackMode != nil {
		current.DefaultFeedbackMode = *patch.DefaultFeedbackMode
	}
	if patch.FsrsVersion != nil {
		if *patch.FsrsVersion != "fsrs5" && *patch.FsrsVersion != "fsrs6" {
			return nil, fmt.Errorf("%w: fsrs_version must be 'fsrs5' or 'fsrs6'", ErrInvalidSettings)
		}
		current.FsrsVersion = *patch.FsrsVersion
	}
	if patch.FsrsParams != nil {
		current.FsrsParams = *patch.FsrsParams
	}
	if patch.Extra != nil {
		current.Extra = *patch.Extra
	}

	if err := s.vaultRepo.UpdateSettings(ctx, current); err != nil {
		return nil, fmt.Errorf("updating settings: %w", err)
	}

	return current, nil
}
