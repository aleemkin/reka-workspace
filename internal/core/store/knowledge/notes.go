package knowledge

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm/clause"
)

// NoteRepo provides data access for notes and their revisions.
type NoteRepo struct {
	db.Handle
}

// NewNoteRepo creates a new NoteRepo.
func NewNoteRepo(database db.Database) *NoteRepo {
	return &NoteRepo{Handle: db.NewHandle(database)}
}

// WithTx returns a NoteRepo operating within an active transaction.
func (repository *NoteRepo) WithTx(tx db.DBTX) *NoteRepo {
	return &NoteRepo{Handle: repository.Handle.WithTx(tx)}
}

func (r *NoteRepo) GetNoteByID(ctx context.Context, id string) (*Note, error) {
	return db.One[Note](r.Query(ctx).Table("notes").Where("id = ?", id))
}
func (r *NoteRepo) GetNoteByPath(ctx context.Context, vaultID, path string) (*Note, error) {
	return db.One[Note](r.Query(ctx).Table("notes").Where("vault_id = ? AND path = ?", vaultID, path))
}
func (r *NoteRepo) UpsertNote(ctx context.Context, note *Note) error {
	return r.Query(ctx).Table("notes").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"path", "title", "lifecycle", "enrolled", "knowledge_state", "importance", "marked_for_review_at", "current_revision_id", "last_seen_at", "updated_at", "archived_at"})}).Create(note).Error
}
func (r *NoteRepo) ListNotes(ctx context.Context, vaultID, lifecycle string, enrolled *bool, limit int, cursor string) ([]Note, string, error) {
	query := r.Query(ctx).Table("notes").Select("notes.*, COALESCE((SELECT extraction_state FROM note_revisions WHERE id=notes.current_revision_id),'') AS extraction_state, COALESCE((SELECT processing_progress FROM note_revisions WHERE id=notes.current_revision_id),'') AS processing_progress").Where("vault_id = ?", vaultID)
	if lifecycle != "" {
		query = query.Where("lifecycle = ?", lifecycle)
	}
	if enrolled != nil {
		flag := 0
		if *enrolled {
			flag = 1
		}
		query = query.Where("enrolled = ?", flag)
	}
	if cursor != "" {
		query = query.Where("id > ?", cursor)
	}
	var notes []Note
	err := query.Order("id ASC").Limit(limit).Find(&notes).Error
	next := ""
	if len(notes) > 0 && len(notes) == limit {
		next = notes[len(notes)-1].ID
	}
	return notes, next, err
}
