package practice

import (
	"context"
	"database/sql"
	"fmt"
)

// GetPracticeHistory retrieves chronological review entries for a vault with question and concept metadata.
func (r *ReviewLogRepo) GetPracticeHistory(ctx context.Context, filter PracticeHistoryFilter) ([]PracticeHistoryEntry, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	query := `
		SELECT 
			rl.id, rl.attempt_id, rl.concept_id, cv.title, c.note_id, note.title,
			COALESCE(qv.question_text, ''), COALESCE(q.qtype, ''),
			rl.rating, rl.state_before, rl.stability_after, rl.interval_days, rl.reviewed_at
		FROM review_log rl
		JOIN concepts c ON c.id = rl.concept_id
		JOIN notes note ON note.id = c.note_id
		JOIN concept_versions cv ON cv.id = c.current_version_id
		LEFT JOIN attempts a ON a.id = rl.attempt_id
		LEFT JOIN question_versions qv ON qv.id = a.question_version_id
		LEFT JOIN questions q ON q.id = qv.question_id
		WHERE note.vault_id = ? AND rl.voided_at IS NULL
	`
	args := []any{filter.VaultID}

	if filter.Since > 0 {
		query += " AND rl.reviewed_at >= ?"
		args = append(args, filter.Since)
	}
	if filter.Until > 0 {
		query += " AND rl.reviewed_at <= ?"
		args = append(args, filter.Until)
	}

	query += " ORDER BY rl.reviewed_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying practice history: %w", err)
	}
	defer rows.Close()

	var entries []PracticeHistoryEntry
	for rows.Next() {
		var entry PracticeHistoryEntry
		var attID sql.NullString
		err := rows.Scan(
			&entry.ReviewLogID, &attID, &entry.ConceptID, &entry.ConceptTitle, &entry.NoteID, &entry.NoteTitle,
			&entry.QuestionText, &entry.QType,
			&entry.Rating, &entry.StateBefore, &entry.StabilityAfter, &entry.IntervalDays, &entry.ReviewedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning practice history entry: %w", err)
		}
		if attID.Valid {
			entry.AttemptID = &attID.String
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
