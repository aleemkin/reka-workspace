-- name: GetReviewTotals :one
SELECT COUNT(*)::bigint AS total_reviews,
       COUNT(*) FILTER (WHERE rl.rating >= 2)::bigint AS passed_reviews,
       COUNT(*) FILTER (WHERE rl.reviewed_at >= sqlc.arg(start_of_day)::bigint)::bigint AS reviews_today
FROM review_log rl
JOIN concepts c ON c.id = rl.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = sqlc.arg(vault_id) AND rl.voided_at IS NULL;

-- name: ListReviewDates :many
SELECT DISTINCT to_char(to_timestamp(rl.reviewed_at / 1000.0) AT TIME ZONE 'UTC', 'YYYY-MM-DD')::text AS review_date
FROM review_log rl
JOIN concepts c ON c.id = rl.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = $1 AND rl.voided_at IS NULL
ORDER BY review_date DESC LIMIT 365;

-- name: GetStabilityTotals :one
SELECT COALESCE(AVG(cs.stability), 0)::double precision AS average_stability,
       COUNT(*) FILTER (WHERE cs.stability < 3.0)::bigint AS volatile_count,
       COUNT(*) FILTER (WHERE cs.stability >= 3.0 AND cs.stability <= 30.0)::bigint AS consolidating_count,
       COUNT(*) FILTER (WHERE cs.stability > 30.0)::bigint AS crystallized_count,
       COUNT(*) FILTER (WHERE cs.active_misconception = 1)::bigint AS misconceptions_count
FROM concept_schedule cs
JOIN concepts c ON c.id = cs.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = $1 AND note.lifecycle = 'active' AND c.status = 'active';

-- name: CountForecastReviews :one
SELECT COUNT(*) FROM concept_schedule cs
JOIN concepts c ON c.id = cs.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = sqlc.arg(vault_id) AND note.lifecycle = 'active'
  AND note.enrolled = 1 AND c.status = 'active' AND cs.reps > 0
  AND cs.due_at >= sqlc.arg(day_start)::bigint AND cs.due_at <= sqlc.arg(day_end)::bigint;

-- name: ListStrugglingConcepts :many
SELECT c.id AS concept_id, COALESCE(cv.title, '')::text AS concept_title,
       note.title AS note_title, cs.lapses, cs.stability
FROM concept_schedule cs
JOIN concepts c ON c.id = cs.concept_id
JOIN notes note ON note.id = c.note_id
LEFT JOIN concept_versions cv ON cv.id = c.current_version_id
WHERE note.vault_id = $1 AND note.lifecycle = 'active' AND note.enrolled = 1
  AND c.status = 'active' AND (cs.lapses > 0 OR cs.active_misconception = 1)
ORDER BY cs.lapses DESC, cs.stability ASC LIMIT 5;
