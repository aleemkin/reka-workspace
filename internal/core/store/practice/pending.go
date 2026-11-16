package practice

import (
	"context"
	"database/sql"
	"errors"
)

func (r *AttemptRepo) Pending(ctx context.Context, vault string) (*Attempt, error) {
	var id string
	err := r.SQL().QueryRowContext(ctx, "SELECT id FROM attempts WHERE vault_id=$1 AND pipeline_state='awaiting_input'", vault).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.GetAttemptByID(ctx, id)
}

// PendingDetails validates the pinned source version without disclosing answer material.
func (r *AttemptRepo) PendingDetails(ctx context.Context, a *Attempt) (concept, note string, valid, uploading bool, err error) {
	err = r.SQL().QueryRowContext(ctx, `SELECT cv.title,n.title,
 n.lifecycle='active' AND n.enrolled=1 AND c.status='active' AND q.status='active'
 AND EXISTS (SELECT 1 FROM question_version_concepts link WHERE link.question_version_id=qv.id AND link.concept_id=c.id AND link.concept_version_id=c.current_version_id)
 AND q.vault_id=a.vault_id AND q.primary_concept_id=c.id,
 a.upload_owner IS NOT NULL
 FROM attempts a JOIN concepts c ON c.id=a.concept_id JOIN concept_versions cv ON cv.id=c.current_version_id
 JOIN notes n ON n.id=a.note_id JOIN question_versions qv ON qv.id=a.question_version_id JOIN questions q ON q.id=qv.question_id WHERE a.id=$1`, a.ID).Scan(&concept, &note, &valid, &uploading)
	return
}
func (r *AttemptRepo) ResolvePending(ctx context.Context, id, state string, now int64) error {
	_, err := r.SQL().ExecContext(ctx, `UPDATE attempts SET pipeline_state=$2,resolved_at=$3,rev=rev+1 WHERE id=$1 AND pipeline_state='awaiting_input'`, id, state, now)
	return err
}
