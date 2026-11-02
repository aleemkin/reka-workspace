package system

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka-core/internal/store/base"
	"github.com/aleemkin/reka-core/internal/store/db"
)

// FlagRepo manages operations on user-reported flags.
type FlagRepo struct {
	base.DBTXBase
}

// NewFlagRepo creates a new FlagRepo instance.
func NewFlagRepo(db db.Database) *FlagRepo {
	return &FlagRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a FlagRepo operating within an active transaction.
func (r *FlagRepo) WithTx(tx db.DBTX) *FlagRepo {
	return &FlagRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// InsertFlag records a new flag submission.
func (r *FlagRepo) InsertFlag(ctx context.Context, f *FlaggedItem) error {
	query := `
		INSERT INTO flagged_items (
			id, attempt_id, concept_id, question_version_id, reason, note, status, created_at, resolved_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		f.ID, f.AttemptID, f.ConceptID, f.QuestionVersionID, f.Reason, f.Note, f.Status, f.CreatedAt, f.ResolvedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting flag: %w", err)
	}
	return nil
}

// GetFlagByID retrieves a flagged item by its ID.
func (r *FlagRepo) GetFlagByID(ctx context.Context, id string) (*FlaggedItem, error) {
	query := `
		SELECT id, attempt_id, concept_id, question_version_id, reason, note, status, created_at, resolved_at
		FROM flagged_items WHERE id = ?
	`
	var f FlaggedItem
	var attID, concID, qvID, noteStr sql.NullString
	var resAt sql.NullInt64

	err := r.Reader().QueryRowContext(ctx, query, id).Scan(
		&f.ID, &attID, &concID, &qvID, &f.Reason, &noteStr, &f.Status, &f.CreatedAt, &resAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("getting flag: %w", err)
	}
	if attID.Valid {
		f.AttemptID = &attID.String
	}
	if concID.Valid {
		f.ConceptID = &concID.String
	}
	if qvID.Valid {
		f.QuestionVersionID = &qvID.String
	}
	if noteStr.Valid {
		f.Note = &noteStr.String
	}
	if resAt.Valid {
		f.ResolvedAt = &resAt.Int64
	}
	return &f, nil
}

// UpdateFlagStatus updates the resolution status and resolved_at timestamp of a flag.
func (r *FlagRepo) UpdateFlagStatus(ctx context.Context, id, status string, resolvedAt *int64) error {
	query := `UPDATE flagged_items SET status = ?, resolved_at = ? WHERE id = ?`
	_, err := r.Writer().ExecContext(ctx, query, status, resolvedAt, id)
	if err != nil {
		return fmt.Errorf("updating flag status: %w", err)
	}
	return nil
}
