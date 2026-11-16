package knowledge

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/aleemkin/reka/internal/core/domain/notes"
	"gorm.io/gorm/clause"
)

func (r *NoteRepo) ArchiveNote(ctx context.Context, id string, now int64) error {
	return r.Query(ctx).Table("notes").Where("id = ?", id).Updates(map[string]any{"lifecycle": "archived", "archived_at": now, "updated_at": now}).Error
}
func (r *NoteRepo) ArchiveNotesNotInList(ctx context.Context, vaultID string, paths []string, now int64) (int64, error) {
	query := r.Query(ctx).Table("notes").Where("vault_id = ? AND archived_at IS NULL", vaultID)
	if len(paths) > 0 {
		query = query.Where("path NOT IN ?", paths)
	}
	result := query.Updates(map[string]any{"lifecycle": "archived", "archived_at": now, "updated_at": now})
	return result.RowsAffected, result.Error
}
func (r *NoteRepo) FindArchivedByMinHash(ctx context.Context, vaultID string, hash []byte, threshold float64) (*Note, float64, error) {
	var rows []struct {
		Note    `gorm:"embedded"`
		Minhash []byte
	}
	err := r.Query(ctx).Table("notes n").Select("n.*, r.minhash").Joins("JOIN note_revisions r ON n.current_revision_id=r.id").Where("n.vault_id = ? AND n.archived_at IS NOT NULL", vaultID).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	var best *Note
	score := -1.0
	for i := range rows {
		similarity := notes.JaccardSimilarity(hash, rows[i].Minhash)
		if similarity >= threshold && similarity > score {
			best = &rows[i].Note
			score = similarity
		}
	}
	if best == nil {
		return nil, 0, fmt.Errorf("no matching archived note found")
	}
	return best, score, nil
}
func (r *NoteRepo) RenameNote(ctx context.Context, vaultID, from, to string, now int64) (*Note, error) {
	var note Note
	result := r.Query(ctx).Table("notes").Model(&note).Clauses(clause.Returning{}).Where("vault_id = ? AND path = ?", vaultID, from).Updates(map[string]any{"path": to, "updated_at": now})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, sql.ErrNoRows
	}
	return &note, nil
}
