package knowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/aleemkin/reka/internal/core/domain/notes"
)

// ArchiveNote marks a note as archived.
func (repository *NoteRepo) ArchiveNote(ctx context.Context, noteID string, now int64) error {
	query := `UPDATE notes SET lifecycle = 'archived', archived_at = ?, updated_at = ? WHERE id = ?`
	_, err := repository.Writer().ExecContext(ctx, query, now, now, noteID)
	if err != nil {
		return fmt.Errorf("failed to archive note: %w", err)
	}
	return nil
}

// ArchiveNotesNotInList marks all active notes in a vault as archived if their path is not in livePaths.
func (repository *NoteRepo) ArchiveNotesNotInList(ctx context.Context, vaultID string, livePaths []string, now int64) (int64, error) {
	if len(livePaths) == 0 {
		query := `UPDATE notes SET lifecycle = 'archived', archived_at = ?, updated_at = ? WHERE vault_id = ? AND archived_at IS NULL`
		res, err := repository.Writer().ExecContext(ctx, query, now, now, vaultID)
		if err != nil {
			return 0, fmt.Errorf("failed to archive all notes: %w", err)
		}
		return res.RowsAffected()
	}

	placeholders := make([]string, len(livePaths))
	args := make([]any, 0, len(livePaths)+3)
	args = append(args, now, now, vaultID)
	for i, p := range livePaths {
		placeholders[i] = "?"
		args = append(args, p)
	}

	query := fmt.Sprintf(`
		UPDATE notes 
		SET lifecycle = 'archived', archived_at = ?, updated_at = ? 
		WHERE vault_id = ? AND archived_at IS NULL AND path NOT IN (%s)
	`, strings.Join(placeholders, ","))

	res, err := repository.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to archive notes not in list: %w", err)
	}
	return res.RowsAffected()
}

// FindArchivedByMinHash scans archived notes in a vault to find any previously deleted note
// with Jaccard similarity >= threshold against the candidate MinHash signature.
func (repository *NoteRepo) FindArchivedByMinHash(ctx context.Context, vaultID string, minhash []byte, threshold float64) (*Note, float64, error) {
	query := `
		SELECT c.id, c.vault_id, c.path, c.title, c.lifecycle, c.enrolled, c.knowledge_state, 
		       c.importance, c.marked_for_review_at, c.current_revision_id, c.last_seen_at, c.updated_at, c.archived_at,
		       cr.minhash
		FROM notes c
		JOIN note_revisions cr ON c.current_revision_id = cr.id
		WHERE c.vault_id = ? AND c.archived_at IS NOT NULL
	`
	rows, err := repository.Reader().QueryContext(ctx, query, vaultID)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query archived notes: %w", err)
	}
	defer rows.Close()

	var bestNote *Note
	var bestSim float64 = -1.0

	for rows.Next() {
		var note Note
		var enr int
		var candHash []byte
		err := rows.Scan(
			&note.ID, &note.VaultID, &note.Path, &note.Title, &note.Lifecycle, &enr, &note.KnowledgeState,
			&note.Importance, &note.MarkedForReviewAt, &note.CurrentRevisionID, &note.LastSeenAt, &note.UpdatedAt, &note.ArchivedAt,
			&candHash,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to scan note: %w", err)
		}
		note.Enrolled = (enr == 1)

		sim := notes.JaccardSimilarity(minhash, candHash)
		if sim >= threshold && sim > bestSim {
			bestSim = sim
			bc := note
			bestNote = &bc
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("rows error: %w", err)
	}
	if bestNote == nil {
		return nil, 0, fmt.Errorf("no matching archived note found")
	}
	return bestNote, bestSim, nil
}

// RenameNote updates the path of an existing note within a vault and updates its updated_at timestamp.
func (repository *NoteRepo) RenameNote(ctx context.Context, vaultID, fromPath, toPath string, now int64) (*Note, error) {
	query := `
		UPDATE notes 
		SET path = ?, updated_at = ? 
		WHERE vault_id = ? AND path = ?
		RETURNING id, vault_id, path, title, lifecycle, enrolled, knowledge_state, 
		          importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
	`
	row := repository.Writer().QueryRowContext(ctx, query, toPath, now, vaultID, fromPath)
	note, err := scanNote(row)
	if err != nil {
		return nil, fmt.Errorf("failed to rename note: %w", err)
	}
	return note, nil
}
