package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/aleemkin/reka/internal/platform/postgres/db"
)

func (r *NoteRepo) InsertRevision(ctx context.Context, revision *NoteRevision) error {
	return r.Query(ctx).Table("note_revisions").Create(revision).Error
}
func (r *NoteRepo) GetLatestRevision(ctx context.Context, noteID string) (*NoteRevision, error) {
	return db.One[NoteRevision](r.Query(ctx).Table("note_revisions r").Select("r.*").Joins("JOIN notes n ON n.current_revision_id=r.id").Where("n.id = ?", noteID))
}
func (r *NoteRepo) UpdateNoteCurrentRevision(ctx context.Context, noteID, revisionID string, now int64) error {
	return r.Query(ctx).Table("notes").Where("id = ?", noteID).Updates(map[string]any{"current_revision_id": revisionID, "updated_at": now}).Error
}
func (r *NoteRepo) GetRevisionByID(ctx context.Context, id string) (*NoteRevision, error) {
	return db.One[NoteRevision](r.Query(ctx).Table("note_revisions").Where("id = ?", id))
}
func (r *NoteRepo) UpdateRevisionExtractionState(ctx context.Context, id, state string) error {
	return r.Query(ctx).Table("note_revisions").Where("id = ?", id).Update("extraction_state", state).Error
}
func (r *NoteRepo) SaveExtractionProgress(ctx context.Context, revisionID, userID, progress string) error {
	return r.Query(ctx).Exec(`UPDATE note_revisions r SET processing_progress=? FROM notes n JOIN vaults v ON v.id=n.vault_id WHERE r.id=? AND r.note_id=n.id AND v.user_id=?`, progress, revisionID, userID).Error
}

func (r *NoteRepo) MarkExtractionFailed(ctx context.Context, noteID, revisionID string) error {
	return r.Query(ctx).Exec(`UPDATE note_revisions r SET extraction_state='failed' FROM notes n WHERE r.id=? AND n.id=? AND r.note_id=n.id AND n.current_revision_id=r.id AND r.extraction_state IN ('pending','running')`, revisionID, noteID).Error
}
func (r *NoteRepo) RetryFailedExtraction(ctx context.Context, noteID string) (string, bool, error) {
	var id string
	err := r.Query(ctx).Raw(`UPDATE note_revisions r SET extraction_state='pending' FROM notes n WHERE n.id=? AND r.id=n.current_revision_id AND r.extraction_state='failed' RETURNING r.id`, noteID).Row().Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}
