package postgres

import (
	"context"
	"errors"
)

// LockRecordingGrants serializes upload grant allocation across a user's vaults.
func (r *AttemptRepo) LockRecordingGrants(ctx context.Context, userID string) error {
	tx := r.Tx()
	if tx == nil {
		return errors.New("recording grant lock requires a transaction")
	}
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('recording:' || $1, 0))", userID)
	return err
}

func (r *AttemptRepo) CountActiveRecordingGrants(ctx context.Context, userID, excludeAttemptID string, now int64) (int, error) {
	var count int
	err := r.SQL().QueryRowContext(ctx, `SELECT count(*) FROM attempts a JOIN vaults v ON v.id=a.vault_id
		WHERE v.user_id=$1 AND a.pipeline_state='awaiting_input' AND a.recording_expires_at>$2 AND a.recording_key IS NOT NULL AND a.id<>$3`,
		userID, now, excludeAttemptID).Scan(&count)
	return count, err
}

func (r *AttemptRepo) SaveRecordingGrant(ctx context.Context, id, key, digest string, size, expires int64) error {
	_, err := r.SQL().ExecContext(ctx, `UPDATE attempts SET recording_key=$2,recording_size=$3,recording_digest=$4,recording_expires_at=$5
		WHERE id=$1`, id, key, size, digest, expires)
	return err
}

func (r *AttemptRepo) ConfirmRecording(ctx context.Context, id, etag string, now int64) error {
	_, err := r.SQL().ExecContext(ctx, `UPDATE attempts SET pipeline_state='received', recording_etag=$2,
		recording_expires_at=NULL, submitted_at=$3, rev=rev+1 WHERE id=$1`, id, etag, now)
	return err
}

func (r *AttemptRepo) ResetRecording(ctx context.Context, id string, revision int) (bool, error) {
	result, err := r.SQL().ExecContext(ctx, `UPDATE attempts SET pipeline_state='awaiting_input', rev=rev+1, error=NULL,
		submitted_at=NULL, recording_dispatches=0, recording_key=NULL, recording_etag=NULL, recording_digest=NULL, recording_size=NULL, recording_expires_at=NULL
		WHERE id=$1 AND rev=$2`, id, revision)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (r *AttemptRepo) TransitionRecording(ctx context.Context, id, state string) error {
	_, err := r.SQL().ExecContext(ctx, `UPDATE attempts SET pipeline_state=$2,
		recording_dispatches=recording_dispatches+CASE WHEN $2='transcribing' THEN 1 ELSE 0 END WHERE id=$1`, id, state)
	return err
}

func (r *AttemptRepo) FailRecording(ctx context.Context, id string, revision int) error {
	_, err := r.SQL().ExecContext(ctx, `UPDATE attempts SET pipeline_state='failed', error='recording_failed', rev=rev+1
		WHERE id=$1 AND rev=$2 AND pipeline_state IN ('received','transcribing')`, id, revision)
	return err
}
