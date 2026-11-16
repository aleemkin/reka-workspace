package practice

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
)

// ReviewLogRepo provides data access for the append-only review log and practice history.
type ReviewLogRepo struct {
	db.Handle
}

// NewReviewLogRepo creates a new ReviewLogRepo.
func NewReviewLogRepo(database db.Database) *ReviewLogRepo {
	return &ReviewLogRepo{Handle: db.NewHandle(database)}
}

// WithTx returns a ReviewLogRepo operating within an active transaction.
func (r *ReviewLogRepo) WithTx(tx db.DBTX) *ReviewLogRepo {
	return &ReviewLogRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *ReviewLogRepo) InsertReviewLog(ctx context.Context, review *ReviewLog) error {
	return r.Query(ctx).Table("review_log").Create(review).Error
}
func (r *ReviewLogRepo) VoidReviewLogByAttemptID(ctx context.Context, id string, now int64) (*ReviewLog, error) {
	review, err := r.GetActiveReviewLogByAttemptID(ctx, id)
	if err != nil || review == nil {
		return nil, err
	}
	if err = r.Query(ctx).Table("review_log").Where("id = ?", review.ID).Update("voided_at", now).Error; err != nil {
		return nil, err
	}
	review.VoidedAt = &now
	return review, nil
}
func (r *ReviewLogRepo) GetActiveReviewLogByAttemptID(ctx context.Context, id string) (*ReviewLog, error) {
	return db.Optional[ReviewLog](r.Query(ctx).Table("review_log").Where("attempt_id = ? AND voided_at IS NULL", id))
}
func (r *ReviewLogRepo) CountReviewsSince(ctx context.Context, vault string, since int64) (int, error) {
	var count int64
	err := r.Query(ctx).Table("review_log rl").Joins("JOIN concepts c ON c.id=rl.concept_id").Joins("JOIN notes n ON n.id=c.note_id").Where("n.vault_id = ? AND rl.reviewed_at >= ? AND rl.voided_at IS NULL", vault, since).Count(&count).Error
	return int(count), err
}
