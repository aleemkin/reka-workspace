package knowledge

import (
	"context"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm/clause"
)

var ErrVaultNotFound = errors.New("vault not found")

// VaultRepo provides data access for Vault and VaultSettings entities.
type VaultRepo struct {
	db.Handle
}

// NewVaultRepo initializes a new VaultRepo.
func NewVaultRepo(database db.Database) *VaultRepo {
	return &VaultRepo{Handle: db.NewHandle(database)}
}

// WithTx returns a VaultRepo operating within an active transaction.
func (r *VaultRepo) WithTx(tx db.DBTX) *VaultRepo {
	return &VaultRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *VaultRepo) UpsertVault(ctx context.Context, id, name string, now int64) error {
	return r.UpsertVaultWithUser(ctx, id, "", name, now)
}

// Ownership is immutable: an existing vault can only be renamed by its owner.
func (r *VaultRepo) UpsertVaultWithUser(ctx context.Context, id, user, name string, now int64) error {
	var owner any
	if user != "" {
		owner = user
	}
	result := r.Query(ctx).Exec(`INSERT INTO vaults(id,user_id,name,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name WHERE vaults.user_id=excluded.user_id AND vaults.user_id IS NOT NULL AND vaults.user_id<>''`, id, owner, name, now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrVaultNotFound
	}
	return nil
}
func (r *VaultRepo) GetVault(ctx context.Context, id string) (*Vault, error) {
	return db.One[Vault](r.Query(ctx).Table("vaults").Where("id = ?", id))
}
func (r *VaultRepo) ListVaultsByUserID(ctx context.Context, user string) ([]*Vault, error) {
	var vaults []*Vault
	err := r.Query(ctx).Table("vaults").Where("user_id = ?", user).Order("created_at DESC").Find(&vaults).Error
	return vaults, err
}
func (r *VaultRepo) GetSettings(ctx context.Context, vault string) (*VaultSettings, error) {
	return db.One[VaultSettings](r.Query(ctx).Table("vault_settings").Where("vault_id = ?", vault))
}
func (r *VaultRepo) UpdateSettings(ctx context.Context, settings *VaultSettings) error {
	return r.Query(ctx).Table("vault_settings").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "vault_id"}}, DoUpdates: clause.AssignmentColumns([]string{"desired_retention", "new_concepts_per_day", "new_every_n_reviews", "concept_cooldown_min", "relearn_delay_min", "max_interval_days", "allow_practice_ahead", "day_start_hour", "timezone", "language", "default_feedback_mode", "fsrs_version", "fsrs_params", "extra"})}).Create(settings).Error
}
func (r *VaultRepo) LockVault(ctx context.Context, id string) error {
	if r.Tx() == nil {
		return fmt.Errorf("vault lock requires a transaction")
	}
	return db.LockVault(ctx, r.Tx(), id)
}
