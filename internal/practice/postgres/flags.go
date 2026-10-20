package postgres

import (
	"context"

	"github.com/aleemkin/reka/internal/platform/postgres/db"
)

type FlagRepo struct {
	db.Handle
}

func NewFlagRepo(database db.Database) *FlagRepo {
	return &FlagRepo{Handle: db.NewHandle(database)}
}

func (r *FlagRepo) WithTx(tx db.DBTX) *FlagRepo {
	return &FlagRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *FlagRepo) InsertFlag(ctx context.Context, flag *FlaggedItem) error {
	return r.Query(ctx).Table("flagged_items").Create(flag).Error
}

type FlaggedItem struct {
	ID                string  `json:"id"`
	AttemptID         *string `json:"attempt_id"`
	ConceptID         *string `json:"concept_id"`
	QuestionVersionID *string `json:"question_version_id"`
	Reason            string  `json:"reason"`
	Note              *string `json:"note"`
	Status            string  `json:"status"`
	CreatedAt         int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	ResolvedAt        *int64  `json:"resolved_at"`
}
