package system

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
)

// FlagRepo manages operations on user-reported flags.
type FlagRepo struct {
	db.Handle
}

// NewFlagRepo creates a new FlagRepo instance.
func NewFlagRepo(database db.Database) *FlagRepo {
	return &FlagRepo{Handle: db.NewHandle(database)}
}

// WithTx returns a FlagRepo operating within an active transaction.
func (r *FlagRepo) WithTx(tx db.DBTX) *FlagRepo {
	return &FlagRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *FlagRepo) InsertFlag(ctx context.Context, flag *FlaggedItem) error {
	return r.Query(ctx).Table("flagged_items").Create(flag).Error
}
