package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/aleemkin/reka/internal/platform/postgres/db"
	"gorm.io/gorm"
)

type AttemptRepo struct {
	db.Handle
}

func NewAttemptRepo(database db.Database) *AttemptRepo {
	return &AttemptRepo{Handle: db.NewHandle(database)}
}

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

func (r *AttemptRepo) AddTake(ctx context.Context, take *AttemptTake) error {
	if r.Tx() == nil {
		return r.DB().WriteTx(ctx, func(tx *sql.Tx) error { return r.WithTx(tx).AddTake(ctx, take) })
	}
	if err := r.Query(ctx).Table("attempt_takes").Create(take).Error; err != nil {
		return err
	}
	return r.Query(ctx).Table("attempts").Where("id = ?", take.AttemptID).Updates(map[string]any{"takes": gorm.Expr("takes+1"), "final_take": take.TakeNo}).Error
}
func (r *AttemptRepo) EvaluationJobState(ctx context.Context, id string, rev int) (state, blocked string, err error) {
	return r.JobState(ctx, fmt.Sprintf("eval:%s:%d", id, rev))
}

func (r *AttemptRepo) JobState(ctx context.Context, key string) (state, blocked string, err error) {
	err = r.SQL().QueryRowContext(ctx, `SELECT CASE state WHEN 'completed' THEN 'done' WHEN 'cancelled' THEN 'dead' WHEN 'discarded' THEN 'dead' WHEN 'running' THEN 'running' ELSE 'queued' END,COALESCE(metadata->>'reka_blocked','') FROM river_job WHERE kind='reka_learning' AND args->>'dedupe_key'=? ORDER BY id DESC LIMIT 1`, key).Scan(&state, &blocked)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	return state, blocked, err
}
