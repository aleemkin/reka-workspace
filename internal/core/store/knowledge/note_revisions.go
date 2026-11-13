package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// InsertRevision inserts a new note revision.
func (repository *NoteRepo) InsertRevision(ctx context.Context, revision *NoteRevision) error {
	query := `
		INSERT INTO note_revisions (
			id, note_id, raw_hash, semantic_hash, word_count, minhash,
			content, client_mtime, observed_at, extraction_state
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := repository.Writer().ExecContext(ctx, query,
		revision.ID, revision.NoteID, revision.RawHash, revision.SemanticHash, revision.WordCount, revision.Minhash,
		revision.Content, revision.ClientMtime, revision.ObservedAt, revision.ExtractionState,
	)
	if err != nil {
		return fmt.Errorf("failed to insert revision: %w", err)
	}
	return nil
}

// GetLatestRevision retrieves the latest active revision for a note.
func (repository *NoteRepo) GetLatestRevision(ctx context.Context, noteID string) (*NoteRevision, error) {
	query := `
		SELECT r.id, r.note_id, r.raw_hash, r.semantic_hash, r.word_count, r.minhash,
		       r.content, r.client_mtime, r.observed_at, r.extraction_state, r.processing_progress
		FROM note_revisions r
		JOIN notes c ON c.current_revision_id = r.id
		WHERE c.id = ?
	`
	row := repository.Reader().QueryRowContext(ctx, query, noteID)
	var revision NoteRevision
	err := row.Scan(
		&revision.ID, &revision.NoteID, &revision.RawHash, &revision.SemanticHash, &revision.WordCount, &revision.Minhash,
		&revision.Content, &revision.ClientMtime, &revision.ObservedAt, &revision.ExtractionState, &revision.ProcessingProgress,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("latest revision not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get latest revision: %w", err)
	}
	return &revision, nil
}

// UpdateNoteCurrentRevision updates a note's current revision reference.
func (repository *NoteRepo) UpdateNoteCurrentRevision(ctx context.Context, noteID, revisionID string, updatedAt int64) error {
	query := `UPDATE notes SET current_revision_id = ?, updated_at = ? WHERE id = ?`
	_, err := repository.Writer().ExecContext(ctx, query, revisionID, updatedAt, noteID)
	if err != nil {
		return fmt.Errorf("failed to update current revision: %w", err)
	}
	return nil
}

// GetRevisionByID retrieves a specific note revision by its primary key ULID.
func (repository *NoteRepo) GetRevisionByID(ctx context.Context, id string) (*NoteRevision, error) {
	query := `
		SELECT id, note_id, raw_hash, semantic_hash, word_count, minhash,
		       content, client_mtime, observed_at, extraction_state, processing_progress
		FROM note_revisions
		WHERE id = ?
	`
	row := repository.Reader().QueryRowContext(ctx, query, id)
	var revision NoteRevision
	err := row.Scan(
		&revision.ID, &revision.NoteID, &revision.RawHash, &revision.SemanticHash, &revision.WordCount, &revision.Minhash,
		&revision.Content, &revision.ClientMtime, &revision.ObservedAt, &revision.ExtractionState, &revision.ProcessingProgress,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("revision not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get revision: %w", err)
	}
	return &revision, nil
}

// UpdateRevisionExtractionState sets the processing status for an asynchronous note revision extraction job.
func (repository *NoteRepo) UpdateRevisionExtractionState(ctx context.Context, revisionID, state string) error {
	query := `UPDATE note_revisions SET extraction_state = ? WHERE id = ?`
	_, err := repository.Writer().ExecContext(ctx, query, state, revisionID)
	if err != nil {
		return fmt.Errorf("failed to update revision extraction state: %w", err)
	}
	return nil
}

// MarkExtractionFailed records that extraction of a note's current revision
// gave up. Older revisions and finished extractions are left unchanged.
func (repository *NoteRepo) MarkExtractionFailed(ctx context.Context, noteID, revisionID string) error {
	_, err := repository.Writer().ExecContext(ctx, `UPDATE note_revisions r SET extraction_state='failed' FROM notes n
 WHERE r.id=? AND n.id=? AND r.note_id=n.id AND n.current_revision_id=r.id AND r.extraction_state IN ('pending','running')`, revisionID, noteID)
	if err != nil {
		return fmt.Errorf("marking extraction failed: %w", err)
	}
	return nil
}

// RetryFailedExtraction moves the note's current revision from 'failed' back
// to 'pending' and returns it. It returns ok=false when the current revision's
// extraction has not failed.
func (repository *NoteRepo) RetryFailedExtraction(ctx context.Context, noteID string) (revisionID string, ok bool, err error) {
	err = repository.Writer().QueryRowContext(ctx, `UPDATE note_revisions r SET extraction_state='pending' FROM notes n
 WHERE n.id=? AND r.id=n.current_revision_id AND r.extraction_state='failed' RETURNING r.id`, noteID).Scan(&revisionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("retrying extraction: %w", err)
	}
	return revisionID, true, nil
}
