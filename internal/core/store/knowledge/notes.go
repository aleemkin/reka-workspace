package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// NoteRepo provides data access for notes and their revisions.
type NoteRepo struct {
	base.DBTXBase
}

// NewNoteRepo creates a new NoteRepo.
func NewNoteRepo(db db.Database) *NoteRepo {
	return &NoteRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a NoteRepo operating within an active transaction.
func (repository *NoteRepo) WithTx(tx db.DBTX) *NoteRepo {
	return &NoteRepo{DBTXBase: base.NewTxDBTXBase(repository.DB(), tx)}
}

// GetNoteByID retrieves a note by ID.
func (repository *NoteRepo) GetNoteByID(ctx context.Context, id string) (*Note, error) {
	query := `
		SELECT id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
		       importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		FROM notes WHERE id = ?
	`
	row := repository.Reader().QueryRowContext(ctx, query, id)
	return scanNote(row)
}

// GetNoteByPath gets a note by its path within a vault.
func (repository *NoteRepo) GetNoteByPath(ctx context.Context, vaultID, path string) (*Note, error) {
	query := `
		SELECT id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
		       importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		FROM notes WHERE vault_id = ? AND path = ?
	`
	row := repository.Reader().QueryRowContext(ctx, query, vaultID, path)
	return scanNote(row)
}

// UpsertNote inserts a new note or updates an existing one.
func (repository *NoteRepo) UpsertNote(ctx context.Context, note *Note) error {
	query := `
		INSERT INTO notes (
			id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
			importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			path = excluded.path, title = excluded.title, lifecycle = excluded.lifecycle,
			enrolled = excluded.enrolled, knowledge_state = excluded.knowledge_state,
			importance = excluded.importance, marked_for_review_at = excluded.marked_for_review_at,
			current_revision_id = excluded.current_revision_id, last_seen_at = excluded.last_seen_at,
			updated_at = excluded.updated_at, archived_at = excluded.archived_at
	`
	enrolled := 0
	if note.Enrolled {
		enrolled = 1
	}
	_, err := repository.Writer().ExecContext(ctx, query,
		note.ID, note.VaultID, note.Path, note.Title, note.Lifecycle, enrolled, note.KnowledgeState,
		note.Importance, note.MarkedForReviewAt, note.CurrentRevisionID, note.LastSeenAt, note.UpdatedAt, note.ArchivedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to upsert note: %w", err)
	}
	return nil
}

// ListNotes returns notes in a vault with pagination and optional filtering by lifecycle and enrollment.
func (repository *NoteRepo) ListNotes(ctx context.Context, vaultID string, lifecycle string, enrolled *bool, limit int, cursor string) ([]Note, string, error) {
	query := `
		SELECT id, vault_id, path, title, lifecycle, enrolled, knowledge_state,
		       importance, marked_for_review_at, current_revision_id, last_seen_at, updated_at, archived_at,
		       COALESCE((SELECT r.extraction_state FROM note_revisions r WHERE r.id = notes.current_revision_id), ''),
 COALESCE((SELECT r.processing_progress FROM note_revisions r WHERE r.id=notes.current_revision_id),'')
		FROM notes
		WHERE vault_id = ?
	`
	args := []any{vaultID}
	if lifecycle != "" {
		query += " AND lifecycle = ?"
		args = append(args, lifecycle)
	}
	if enrolled != nil {
		enrolledInt := 0
		if *enrolled {
			enrolledInt = 1
		}
		query += " AND enrolled = ?"
		args = append(args, enrolledInt)
	}
	if cursor != "" {
		query += " AND id > ?"
		args = append(args, cursor)
	}
	query += " ORDER BY id ASC LIMIT ?"
	args = append(args, limit)

	rows, err := repository.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("failed to query notes: %w", err)
	}
	defer rows.Close()

	var notes []Note
	for rows.Next() {
		var note Note
		var enr int
		if err := rows.Scan(
			&note.ID, &note.VaultID, &note.Path, &note.Title, &note.Lifecycle, &enr, &note.KnowledgeState,
			&note.Importance, &note.MarkedForReviewAt, &note.CurrentRevisionID, &note.LastSeenAt, &note.UpdatedAt, &note.ArchivedAt,
			&note.ExtractionState, &note.ProcessingProgress,
		); err != nil {
			return nil, "", fmt.Errorf("failed to scan note row: %w", err)
		}
		note.Enrolled = (enr == 1)
		notes = append(notes, note)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("rows error: %w", err)
	}

	var nextCursor string
	if len(notes) > 0 && len(notes) == limit {
		nextCursor = notes[len(notes)-1].ID
	}
	return notes, nextCursor, nil
}

func scanNote(row *sql.Row) (*Note, error) {
	var note Note
	var enrolled int
	err := row.Scan(
		&note.ID, &note.VaultID, &note.Path, &note.Title, &note.Lifecycle, &enrolled, &note.KnowledgeState,
		&note.Importance, &note.MarkedForReviewAt, &note.CurrentRevisionID, &note.LastSeenAt, &note.UpdatedAt, &note.ArchivedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("note not found: %w", err)
		}
		return nil, fmt.Errorf("failed to get note: %w", err)
	}
	note.Enrolled = (enrolled == 1)
	return &note, nil
}
