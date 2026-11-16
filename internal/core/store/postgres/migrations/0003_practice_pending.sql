-- Preserve history while resolving pre-resume duplicate/stale deliveries.
ALTER TABLE attempts ADD COLUMN resolved_at BIGINT;
ALTER TABLE attempts ADD COLUMN upload_digest TEXT;
ALTER TABLE attempts ADD COLUMN upload_owner TEXT;
ALTER TABLE attempts ADD COLUMN upload_until BIGINT;
WITH candidates AS (
 SELECT a.id,a.vault_id,a.created_at,
   n.vault_id=a.vault_id AND n.lifecycle='active' AND n.enrolled=1
   AND c.note_id=a.note_id AND c.status='active'
   AND q.vault_id=a.vault_id AND q.primary_concept_id=c.id AND q.status='active'
   AND jsonb_exists(qv.concept_version_ids::jsonb,c.current_version_id) AS valid
 FROM attempts a
 JOIN notes n ON n.id=a.note_id
 JOIN concepts c ON c.id=a.concept_id
 JOIN question_versions qv ON qv.id=a.question_version_id
 JOIN questions q ON q.id=qv.question_id
 WHERE a.pipeline_state='awaiting_input'
), ranked AS (
 SELECT id,valid,row_number() OVER (PARTITION BY vault_id ORDER BY valid DESC,created_at DESC,id DESC) AS position
 FROM candidates
)
UPDATE attempts SET pipeline_state='cancelled',rev=rev+1,error='superseded or stale pending question'
WHERE id IN (SELECT id FROM ranked WHERE position>1 OR NOT valid);
CREATE UNIQUE INDEX attempts_pending_vault ON attempts(vault_id) WHERE pipeline_state='awaiting_input';
