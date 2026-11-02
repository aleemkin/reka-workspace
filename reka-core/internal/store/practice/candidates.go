package practice

import (
	"context"
	"fmt"
	"strings"

	"github.com/aleemkin/reka-core/internal/store/base"
	"github.com/aleemkin/reka-core/internal/store/db"
)

// PracticeRepo provides data access for practice item ranking and candidate selection.
type PracticeRepo struct {
	base.DBTXBase
}

// NewPracticeRepo creates a new PracticeRepo.
func NewPracticeRepo(db db.Database) *PracticeRepo {
	return &PracticeRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a PracticeRepo operating within an active transaction.
func (r *PracticeRepo) WithTx(tx db.DBTX) *PracticeRepo {
	return &PracticeRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// LoadCandidates retrieves all eligible practice candidates matching cooldown and active filters.
func (r *PracticeRepo) LoadCandidates(ctx context.Context, filter CandidateFilter) ([]CandidateRow, error) {
	cooldownThreshold := filter.NowMS - filter.CooldownMS
	query := `
		SELECT 
			c.id, c.card_id, c.position,
			cs.stability, cs.difficulty, cs.due_at, COALESCE(cs.last_reviewed_at, 0),
			cs.reps, cs.state, cs.active_misconception,
			cv.importance, (card.marked_for_review_at IS NOT NULL) AS marked_for_review,
			cv.id AS concept_version_id, cv.title, cv.statement, cv.key_terms, cv.anchors,
			card.title AS card_title, card.path AS card_path,
			EXISTS (SELECT 1 FROM attempts a WHERE a.concept_id = c.id AND a.created_at > ?) AS in_cooldown
		FROM concepts c
		JOIN cards card ON card.id = c.card_id
		JOIN concept_versions cv ON cv.id = c.current_version_id
		JOIN concept_schedule cs ON cs.concept_id = c.id
		WHERE card.vault_id = ?
		  AND card.lifecycle = 'active'
		  AND card.enrolled = 1
		  AND c.status = 'active'
	`
	args := []any{cooldownThreshold, filter.VaultID}

	if len(filter.CardIDs) > 0 {
		placeholders := make([]string, len(filter.CardIDs))
		for i, id := range filter.CardIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		query += fmt.Sprintf(" AND card.id IN (%s)", strings.Join(placeholders, ","))
	}

	rows, err := r.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying candidates: %w", err)
	}
	defer rows.Close()

	var result []CandidateRow
	for rows.Next() {
		var row CandidateRow
		var miscon int
		var marked, inCooldown bool
		err := rows.Scan(
			&row.ConceptID, &row.CardID, &row.Position,
			&row.Stability, &row.Difficulty, &row.DueAtMS, &row.LastReviewedAtMS,
			&row.Reps, &row.State, &miscon,
			&row.Importance, &marked,
			&row.ConceptVersionID, &row.Title, &row.Statement, &row.KeyTermsJSON, &row.AnchorsJSON,
			&row.CardTitle, &row.CardPath,
			&inCooldown,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning candidate: %w", err)
		}
		row.ActiveMisconception = (miscon == 1)
		row.MarkedForReview = marked
		row.InCooldown = inCooldown
		result = append(result, row)
	}
	return result, rows.Err()
}
