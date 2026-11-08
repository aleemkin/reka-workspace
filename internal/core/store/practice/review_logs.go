package practice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// ReviewLogRepo provides data access for the append-only review log and practice history.
type ReviewLogRepo struct {
	base.DBTXBase
}

// NewReviewLogRepo creates a new ReviewLogRepo.
func NewReviewLogRepo(db db.Database) *ReviewLogRepo {
	return &ReviewLogRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a ReviewLogRepo operating within an active transaction.
func (r *ReviewLogRepo) WithTx(tx db.DBTX) *ReviewLogRepo {
	return &ReviewLogRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// InsertReviewLog appends a new review record to the log.
func (r *ReviewLogRepo) InsertReviewLog(ctx context.Context, rl *ReviewLog) error {
	query := `
		INSERT INTO review_log (
			id, concept_id, attempt_id, rating, source,
			reviewed_at, elapsed_days, state_before, stability_before, difficulty_before,
			retrievability, stability_after, difficulty_after, interval_days,
			params_version, voided_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		rl.ID, rl.ConceptID, rl.AttemptID, rl.Rating, rl.Source,
		rl.ReviewedAt, rl.ElapsedDays, rl.StateBefore, rl.StabilityBefore, rl.DifficultyBefore,
		rl.Retrievability, rl.StabilityAfter, rl.DifficultyAfter, rl.IntervalDays,
		rl.ParamsVersion, rl.VoidedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting review log: %w", err)
	}
	return nil
}

// VoidReviewLogByAttemptID marks the active review log for an attempt as voided.
func (r *ReviewLogRepo) VoidReviewLogByAttemptID(ctx context.Context, attemptID string, voidedAt int64) (*ReviewLog, error) {
	active, err := r.GetActiveReviewLogByAttemptID(ctx, attemptID)
	if err != nil || active == nil {
		return nil, err
	}

	query := `UPDATE review_log SET voided_at = ? WHERE id = ?`
	if _, err := r.Writer().ExecContext(ctx, query, voidedAt, active.ID); err != nil {
		return nil, fmt.Errorf("voiding review log: %w", err)
	}
	active.VoidedAt = &voidedAt
	return active, nil
}

// GetActiveReviewLogByAttemptID finds an active (non-voided) review log for an attempt.
func (r *ReviewLogRepo) GetActiveReviewLogByAttemptID(ctx context.Context, attemptID string) (*ReviewLog, error) {
	query := `
		SELECT id, concept_id, attempt_id, rating, source,
		       reviewed_at, elapsed_days, state_before, stability_before, difficulty_before,
		       retrievability, stability_after, difficulty_after, interval_days,
		       params_version, voided_at
		FROM review_log
		WHERE attempt_id = ? AND voided_at IS NULL
		LIMIT 1
	`
	row := r.Reader().QueryRowContext(ctx, query, attemptID)
	var rl ReviewLog
	var attID sql.NullString
	var retrievability sql.NullFloat64
	var vAt sql.NullInt64

	err := row.Scan(
		&rl.ID, &rl.ConceptID, &attID, &rl.Rating, &rl.Source,
		&rl.ReviewedAt, &rl.ElapsedDays, &rl.StateBefore, &rl.StabilityBefore, &rl.DifficultyBefore,
		&retrievability, &rl.StabilityAfter, &rl.DifficultyAfter, &rl.IntervalDays,
		&rl.ParamsVersion, &vAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("finding review log: %w", err)
	}
	if attID.Valid {
		rl.AttemptID = &attID.String
	}
	if retrievability.Valid {
		rl.Retrievability = &retrievability.Float64
	}
	if vAt.Valid {
		rl.VoidedAt = &vAt.Int64
	}
	return &rl, nil
}

// CountReviewsSince returns the count of non-voided reviews for a vault since a given timestamp.
func (r *ReviewLogRepo) CountReviewsSince(ctx context.Context, vaultID string, sinceMS int64) (int, error) {
	query := `
		SELECT COUNT(*)
		FROM review_log rl
		JOIN concepts c ON c.id = rl.concept_id
		JOIN notes note ON note.id = c.note_id
		WHERE note.vault_id = ? AND rl.reviewed_at >= ? AND rl.voided_at IS NULL
	`
	var count int
	err := r.Reader().QueryRowContext(ctx, query, vaultID, sinceMS).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting reviews since: %w", err)
	}
	return count, nil
}
