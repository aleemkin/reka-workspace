package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/aleemkin/reka/internal/platform/postgres/db"
)

var ErrClaimLost = errors.New("job claim lost")

type JobRepo struct{ db.Handle }

func NewJobRepo(database db.Database) *JobRepo { return &JobRepo{Handle: db.NewHandle(database)} }
func (r *JobRepo) WithTx(tx db.DBTX) *JobRepo  { return &JobRepo{Handle: r.Handle.WithTx(tx)} }

func (r *JobRepo) AssertClaim(ctx context.Context, id, token string) error {
	var state, current string
	if err := r.SQL().QueryRowContext(ctx, `SELECT state,COALESCE(metadata->>'reka_claim','') FROM river_job WHERE id=? FOR UPDATE`, id).Scan(&state, &current); err != nil {
		return ErrClaimLost
	}
	if state != "running" || current != token {
		return ErrClaimLost
	}
	return nil
}
func fenced(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrClaimLost
	}
	return nil
}
