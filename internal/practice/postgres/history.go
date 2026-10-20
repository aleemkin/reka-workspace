package postgres

import (
	"context"
	"database/sql"
)

func (r *ReviewLogRepo) GetPracticeHistory(ctx context.Context, filter PracticeHistoryFilter) ([]PracticeHistoryEntry, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var entries []PracticeHistoryEntry
	err := r.Query(ctx).Raw(`SELECT rl.id AS review_log_id, rl.attempt_id, rl.concept_id, cv.title AS concept_title,
       c.note_id, note.title AS note_title,
       COALESCE(qv.question_text, '')::text AS question_text,
       COALESCE(q.qtype, '')::text AS qtype,
       rl.rating, rl.state_before, rl.stability_after, rl.interval_days, rl.reviewed_at
FROM review_log rl
JOIN concepts c ON c.id = rl.concept_id
JOIN notes note ON note.id = c.note_id
JOIN concept_versions cv ON cv.id = c.current_version_id
LEFT JOIN attempts a ON a.id = rl.attempt_id
LEFT JOIN question_versions qv ON qv.id = a.question_version_id
LEFT JOIN questions q ON q.id = qv.question_id
WHERE note.vault_id = @vault_id AND rl.voided_at IS NULL
  AND (CAST(@since AS bigint) <= 0 OR rl.reviewed_at >= @since)
  AND (CAST(@until AS bigint) <= 0 OR rl.reviewed_at <= @until)
ORDER BY rl.reviewed_at DESC
LIMIT CAST(@page_limit AS bigint)`, sql.Named("vault_id", filter.VaultID), sql.Named("since", filter.Since), sql.Named("until", filter.Until), sql.Named("page_limit", limit)).Scan(&entries).Error
	return entries, err
}
