package practice

import (
	"context"
	"database/sql"

	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/lib/pq"
)

// PracticeRepo provides data access for practice item ranking and candidate selection.
type PracticeRepo struct{ db.Handle }

func NewPracticeRepo(database db.Database) *PracticeRepo {
	return &PracticeRepo{Handle: db.NewHandle(database)}
}

func (r *PracticeRepo) WithTx(tx db.DBTX) *PracticeRepo {
	return &PracticeRepo{Handle: r.Handle.WithTx(tx)}
}

// LoadCandidates preserves source eligibility and uses the transaction-bound GORM session.
func (r *PracticeRepo) LoadCandidates(ctx context.Context, filter CandidateFilter) ([]CandidateRow, error) {
	var rows []CandidateRow
	err := r.Query(ctx).Raw(`SELECT c.id AS concept_id, c.note_id, c.position,
       cs.stability, cs.difficulty, cs.due_at,
       COALESCE(cs.last_reviewed_at, 0)::bigint AS last_reviewed_at,
       cs.reps, cs.state, (cs.active_misconception = 1)::boolean AS active_misconception,
       cv.importance, (note.marked_for_review_at IS NOT NULL)::boolean AS marked_for_review,
       cv.id AS concept_version_id, cv.title, cv.statement, cv.key_terms, cv.anchors,
       note.title AS note_title, note.path AS note_path,
       EXISTS (SELECT 1 FROM attempts a WHERE a.concept_id = c.id
               AND a.pipeline_state NOT IN ('awaiting_input','cancelled') AND COALESCE(a.submitted_at,a.resolved_at,a.created_at) > CAST(@cooldown_threshold AS bigint)) AS in_cooldown
FROM concepts c
JOIN notes note ON note.id = c.note_id
JOIN concept_versions cv ON cv.id = c.current_version_id
JOIN concept_schedule cs ON cs.concept_id = c.id
WHERE note.vault_id = @vault_id
  AND note.lifecycle = 'active' AND note.enrolled = 1 AND c.status = 'active'
  AND EXISTS (SELECT 1 FROM questions q JOIN question_versions qv ON qv.question_id=q.id JOIN question_version_concepts link ON link.question_version_id=qv.id AND link.concept_id=c.id AND link.concept_version_id=c.current_version_id WHERE q.primary_concept_id=c.id AND q.status='active')
  AND (NOT CAST(@filter_notes AS boolean) OR note.id = ANY(CAST(@note_ids AS text[])))`, sql.Named("vault_id", filter.VaultID), sql.Named("cooldown_threshold", filter.NowMS-filter.CooldownMS), sql.Named("filter_notes", len(filter.NoteIDs) > 0), sql.Named("note_ids", pq.Array(filter.NoteIDs))).Scan(&rows).Error
	return rows, err
}
