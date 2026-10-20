package postgres

import (
	"context"
	"database/sql"
	"errors"
)

func (r *NoteRepo) Checkpoint(ctx context.Context, vault string) (string, error) {
	var sequence string
	err := r.SQL().QueryRowContext(ctx, `SELECT sequence FROM couch_checkpoints WHERE vault_id=?`, vault).Scan(&sequence)
	if errors.Is(err, sql.ErrNoRows) {
		return "0", nil
	}
	return sequence, err
}

func (r *NoteRepo) SaveCheckpoint(ctx context.Context, vault, sequence string) error {
	_, err := r.SQL().ExecContext(ctx, `INSERT INTO couch_checkpoints(vault_id,sequence) VALUES(?,?) ON CONFLICT(vault_id) DO UPDATE SET sequence=excluded.sequence`, vault, sequence)
	return err
}

func (r *NoteRepo) PreviousDocument(ctx context.Context, vault, path string) (revision, noteID string, err error) {
	err = r.SQL().QueryRowContext(ctx, `SELECT revision,note_id FROM couch_documents WHERE vault_id=? AND path=?`, vault, path).Scan(&revision, &noteID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func (r *NoteRepo) ArchiveDocument(ctx context.Context, vault, path, noteID string, now int64) error {
	_, err := r.SQL().ExecContext(ctx, `UPDATE notes SET lifecycle='archived',archived_at=?,updated_at=? WHERE id=? AND vault_id=? AND path=?`, now, now, noteID, vault, path)
	return err
}

// MoveDocument archives the prior occupant of the destination within the note projection transaction.
func (r *NoteRepo) MoveDocument(ctx context.Context, vault, path, noteID string, now int64) error {
	if _, err := r.SQL().ExecContext(ctx, `UPDATE notes SET path='.reka-history/' || id || '.md', lifecycle='archived', archived_at=?, updated_at=? WHERE vault_id=? AND path=? AND id<>?`, now, now, vault, path, noteID); err != nil {
		return err
	}
	_, err := r.SQL().ExecContext(ctx, `UPDATE notes SET path=?,title=?,updated_at=? WHERE id=? AND vault_id=?`, path, path, now, noteID, vault)
	return err
}

func (r *NoteRepo) SaveDocument(ctx context.Context, vault, path, revision, noteID string) error {
	_, err := r.SQL().ExecContext(ctx, `INSERT INTO couch_documents(vault_id,path,revision,note_id) VALUES(?,?,?,?) ON CONFLICT(vault_id,path) DO UPDATE SET revision=excluded.revision,note_id=excluded.note_id`, vault, path, revision, noteID)
	return err
}
