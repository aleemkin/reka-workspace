-- name: ListPracticeCandidates :many
SELECT c.id AS concept_id, c.note_id, c.position,
       cs.stability, cs.difficulty, cs.due_at,
       COALESCE(cs.last_reviewed_at, 0)::bigint AS last_reviewed_at,
       cs.reps, cs.state, (cs.active_misconception = 1)::boolean AS active_misconception,
       cv.importance, (note.marked_for_review_at IS NOT NULL)::boolean AS marked_for_review,
       cv.id AS concept_version_id, cv.title, cv.statement, cv.key_terms, cv.anchors,
       note.title AS note_title, note.path AS note_path,
       EXISTS (SELECT 1 FROM attempts a WHERE a.concept_id = c.id
               AND a.pipeline_state NOT IN ('awaiting_input','cancelled') AND COALESCE(a.submitted_at,a.resolved_at,a.created_at) > sqlc.arg(cooldown_threshold)::bigint) AS in_cooldown
FROM concepts c
JOIN notes note ON note.id = c.note_id
JOIN concept_versions cv ON cv.id = c.current_version_id
JOIN concept_schedule cs ON cs.concept_id = c.id
WHERE note.vault_id = sqlc.arg(vault_id)
  AND note.lifecycle = 'active' AND note.enrolled = 1 AND c.status = 'active'
  AND EXISTS (SELECT 1 FROM questions q JOIN question_versions qv ON qv.question_id=q.id WHERE q.primary_concept_id=c.id AND q.status='active' AND jsonb_exists(qv.concept_version_ids::jsonb,c.current_version_id))
  AND (NOT sqlc.arg(filter_notes)::boolean OR note.id = ANY(sqlc.arg(note_ids)::text[]));
