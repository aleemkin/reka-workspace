package practice

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AttemptRepo provides data access for answer attempts, audio takes, and confidence records.
type AttemptRepo struct {
	db.Handle
}

// NewAttemptRepo creates a new AttemptRepo.
func NewAttemptRepo(database db.Database) *AttemptRepo {
	return &AttemptRepo{Handle: db.NewHandle(database)}
}

// WithTx returns an AttemptRepo operating within an active transaction.
func (r *AttemptRepo) WithTx(tx db.DBTX) *AttemptRepo {
	return &AttemptRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *AttemptRepo) InsertAttempt(ctx context.Context, attempt *Attempt) error {
	return r.Query(ctx).Table("attempts").Create(attempt).Error
}
func (r *AttemptRepo) GetAttemptByID(ctx context.Context, id string) (*Attempt, error) {
	return db.Optional[Attempt](r.Query(ctx).Table("attempts").Where("id = ?", id))
}
func (r *AttemptRepo) UpdateAttemptState(ctx context.Context, id, state string, message *string) error {
	return r.Query(ctx).Table("attempts").Where("id = ?", id).Updates(map[string]any{"pipeline_state": state, "rev": gorm.Expr("rev+1"), "error": message}).Error
}
func (r *AttemptRepo) UpdateAttemptTranscript(ctx context.Context, id, transcript, asr, speech string, now int64) error {
	return r.Query(ctx).Table("attempts").Where("id = ?", id).Updates(map[string]any{"transcript": transcript, "asr_meta": asr, "speech_meta": speech, "pipeline_state": "transcribed", "transcribed_at": now, "rev": gorm.Expr("rev+1")}).Error
}

// The take and counter must commit together, including when called outside a service transaction.
func (r *AttemptRepo) AddTake(ctx context.Context, take *AttemptTake) error {
	if r.Tx() == nil {
		return r.DB().WriteTx(ctx, func(tx *sql.Tx) error { return r.WithTx(tx).AddTake(ctx, take) })
	}
	if err := r.Query(ctx).Table("attempt_takes").Create(take).Error; err != nil {
		return err
	}
	return r.Query(ctx).Table("attempts").Where("id = ?", take.AttemptID).Updates(map[string]any{"takes": gorm.Expr("takes+1"), "final_take": take.TakeNo}).Error
}
func (r *AttemptRepo) GetTakesByAttemptID(ctx context.Context, id string) ([]AttemptTake, error) {
	var takes []AttemptTake
	err := r.Query(ctx).Table("attempt_takes").Where("attempt_id = ?", id).Order("take_no ASC").Find(&takes).Error
	return takes, err
}
func (r *AttemptRepo) SaveConfidenceRecord(ctx context.Context, record *ConfidenceRecord) error {
	return r.Query(ctx).Table("confidence_records").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "attempt_id"}}, DoUpdates: clause.AssignmentColumns([]string{"value", "phase", "recorded_at"})}).Create(record).Error
}
func (r *AttemptRepo) GetConfidenceRecord(ctx context.Context, id string) (*ConfidenceRecord, error) {
	return db.Optional[ConfidenceRecord](r.Query(ctx).Table("confidence_records").Where("attempt_id = ?", id))
}
func (r *AttemptRepo) EvaluationJobState(ctx context.Context, id string, rev int) (state, blocked string, err error) {
	var row struct{ Status, BlockedReason string }
	err = r.Query(ctx).Table("jobs").Select("status,blocked_reason").Where("kind='evaluate_attempt' AND dedupe_key = ?", fmt.Sprintf("eval:%s:%d", id, rev)).Order("created_at DESC,id DESC").Limit(1).Scan(&row).Error
	return row.Status, row.BlockedReason, err
}
