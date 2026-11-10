-- name: ListPracticeHistory :many
SELECT rl.id AS review_log_id, rl.attempt_id, rl.concept_id, cv.title AS concept_title,
       c.note_id, note.title AS note_title,
       COALESCE(qv.question_text, '')::text AS question_text,
       COALESCE(q.qtype, '')::text AS q_type,
       rl.rating, rl.state_before, rl.stability_after, rl.interval_days, rl.reviewed_at
FROM review_log rl
JOIN concepts c ON c.id = rl.concept_id
JOIN notes note ON note.id = c.note_id
JOIN concept_versions cv ON cv.id = c.current_version_id
LEFT JOIN attempts a ON a.id = rl.attempt_id
LEFT JOIN question_versions qv ON qv.id = a.question_version_id
LEFT JOIN questions q ON q.id = qv.question_id
WHERE note.vault_id = sqlc.arg(vault_id) AND rl.voided_at IS NULL
  AND (sqlc.arg(since)::bigint <= 0 OR rl.reviewed_at >= sqlc.arg(since))
  AND (sqlc.arg(until)::bigint <= 0 OR rl.reviewed_at <= sqlc.arg(until))
ORDER BY rl.reviewed_at DESC
LIMIT sqlc.arg(page_limit)::bigint;
