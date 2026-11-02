package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka-core/internal/store/base"
	"github.com/aleemkin/reka-core/internal/store/db"
)

var ErrVaultNotFound = errors.New("vault not found")

// VaultRepo provides data access for Vault and VaultSettings entities.
type VaultRepo struct {
	base.DBTXBase
}

// NewVaultRepo initializes a new VaultRepo.
func NewVaultRepo(db db.Database) *VaultRepo {
	return &VaultRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a VaultRepo operating within an active transaction.
func (r *VaultRepo) WithTx(tx db.DBTX) *VaultRepo {
	return &VaultRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// UpsertVault creates or updates a vault without an explicit owner.
func (r *VaultRepo) UpsertVault(ctx context.Context, id, name string, createdAt int64) error {
	return r.UpsertVaultWithUser(ctx, id, "", name, createdAt)
}

// UpsertVaultWithUser creates or updates a vault associated with a specific user ID.
func (r *VaultRepo) UpsertVaultWithUser(ctx context.Context, id, userID, name string, createdAt int64) error {
	var uid any = nil
	if userID != "" {
		uid = userID
	}
	query := `
		INSERT INTO vaults (id, user_id, name, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name
 WHERE vaults.user_id = excluded.user_id AND vaults.user_id IS NOT NULL AND vaults.user_id <> ''
	`
	res, err := r.Writer().ExecContext(ctx, query, id, uid, name, createdAt)
	if err != nil {
		return fmt.Errorf("failed to upsert vault: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrVaultNotFound
	}
	return nil
}

// GetVault retrieves a vault by its ID.
func (r *VaultRepo) GetVault(ctx context.Context, id string) (*Vault, error) {
	query := `SELECT id, COALESCE(user_id, ''), name, created_at FROM vaults WHERE id = ?`
	row := r.Reader().QueryRowContext(ctx, query, id)
	var v Vault
	if err := row.Scan(&v.ID, &v.UserID, &v.Name, &v.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("vault not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get vault: %w", err)
	}
	return &v, nil
}

// ListVaultsByUserID retrieves all vaults owned by a user.
func (r *VaultRepo) ListVaultsByUserID(ctx context.Context, userID string) ([]*Vault, error) {
	query := `
		SELECT id, COALESCE(user_id, ''), name, created_at
		FROM vaults
		WHERE user_id = ?
		ORDER BY created_at DESC
	`
	rows, err := r.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("querying vaults by user: %w", err)
	}
	defer rows.Close()

	var vaults []*Vault
	for rows.Next() {
		var v Vault
		if err := rows.Scan(&v.ID, &v.UserID, &v.Name, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning vault: %w", err)
		}
		vaults = append(vaults, &v)
	}
	return vaults, rows.Err()
}

// AssignLegacyVaults explicitly assigns selected ownerless vaults to an existing user.
// This is a local operator operation; it never changes an existing owner.
func (r *VaultRepo) AssignLegacyVaults(ctx context.Context, userID string, vaultIDs []string) error {
	if userID == "" || len(vaultIDs) == 0 {
		return fmt.Errorf("user ID and selected vault IDs are required")
	}
	return r.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		repo := r.WithTx(tx)
		var found string
		if err := repo.Writer().QueryRowContext(ctx, `SELECT id FROM users WHERE id = ?`, userID).Scan(&found); err != nil {
			return fmt.Errorf("user not found: %w", err)
		}
		for _, vaultID := range vaultIDs {
			result, err := repo.Writer().ExecContext(ctx, `UPDATE vaults SET user_id = ? WHERE id = ? AND (user_id IS NULL OR user_id = '')`, userID, vaultID)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return fmt.Errorf("vault %q is missing or already owned", vaultID)
			}
		}
		return nil
	})
}

// GetSettings retrieves learning settings for a vault.
func (r *VaultRepo) GetSettings(ctx context.Context, vaultID string) (*VaultSettings, error) {
	query := `
		SELECT vault_id, desired_retention, new_concepts_per_day, new_every_n_reviews,
		       concept_cooldown_min, relearn_delay_min, max_interval_days, allow_practice_ahead,
		       day_start_hour, timezone, language, default_feedback_mode, fsrs_version,
		       COALESCE(fsrs_params, ''), extra, model_mode
		FROM vault_settings
		WHERE vault_id = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, vaultID)
	var s VaultSettings
	var practiceAhead int
	err := row.Scan(
		&s.VaultID, &s.DesiredRetention, &s.NewConceptsPerDay, &s.NewEveryNReviews,
		&s.ConceptCooldownMin, &s.RelearnDelayMin, &s.MaxIntervalDays, &practiceAhead,
		&s.DayStartHour, &s.Timezone, &s.Language, &s.DefaultFeedbackMode, &s.FsrsVersion,
		&s.FsrsParams, &s.Extra, &s.ModelMode,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("settings not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get vault settings: %w", err)
	}
	s.AllowPracticeAhead = (practiceAhead == 1)
	return &s, nil
}

// UpdateSettings inserts or updates settings for a vault.
func (r *VaultRepo) UpdateSettings(ctx context.Context, s *VaultSettings) error {
	if s.ModelMode == "" {
		s.ModelMode = "balanced"
	}
	query := `
		INSERT INTO vault_settings (
			vault_id, desired_retention, new_concepts_per_day, new_every_n_reviews,
			concept_cooldown_min, relearn_delay_min, max_interval_days, allow_practice_ahead,
			day_start_hour, timezone, language, default_feedback_mode, fsrs_version, fsrs_params, extra, model_mode
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(vault_id) DO UPDATE SET
			desired_retention = excluded.desired_retention,
			new_concepts_per_day = excluded.new_concepts_per_day,
			new_every_n_reviews = excluded.new_every_n_reviews,
			concept_cooldown_min = excluded.concept_cooldown_min,
			relearn_delay_min = excluded.relearn_delay_min,
			max_interval_days = excluded.max_interval_days,
			allow_practice_ahead = excluded.allow_practice_ahead,
			day_start_hour = excluded.day_start_hour,
			timezone = excluded.timezone,
			language = excluded.language,
			default_feedback_mode = excluded.default_feedback_mode,
			fsrs_version = excluded.fsrs_version,
			fsrs_params = excluded.fsrs_params,
			extra = excluded.extra,
 model_mode = excluded.model_mode
	`
	practiceAhead := 0
	if s.AllowPracticeAhead {
		practiceAhead = 1
	}
	var fsrsParams *string
	if s.FsrsParams != "" {
		fsrsParams = &s.FsrsParams
	}

	_, err := r.Writer().ExecContext(ctx, query,
		s.VaultID, s.DesiredRetention, s.NewConceptsPerDay, s.NewEveryNReviews,
		s.ConceptCooldownMin, s.RelearnDelayMin, s.MaxIntervalDays, practiceAhead,
		s.DayStartHour, s.Timezone, s.Language, s.DefaultFeedbackMode, s.FsrsVersion,
		fsrsParams, s.Extra, s.ModelMode,
	)
	if err != nil {
		return fmt.Errorf("failed to update vault settings: %w", err)
	}
	return nil
}

// LockVault serializes vault mutations across PostgreSQL replicas using a row lock.
func (r *VaultRepo) LockVault(ctx context.Context, id string) error {
	if r.Tx() == nil {
		return fmt.Errorf("vault lock requires a transaction")
	}
	query := `SELECT id FROM vaults WHERE id = ? FOR UPDATE`
	var found string
	return r.Writer().QueryRowContext(ctx, query, id).Scan(&found)
}
