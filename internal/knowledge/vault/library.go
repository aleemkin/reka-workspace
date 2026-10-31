package vault

import (
	"context"
	"database/sql"
	"errors"

	"github.com/aleemkin/reka/internal/auth/identity"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
)

type NoteContent struct {
	NoteID          string `json:"note_id"`
	RevisionID      string `json:"revision_id"`
	Content         string `json:"content"`
	WordCount       int    `json:"word_count"`
	ExtractionState string `json:"extraction_state"`
	UpdatedAt       int64  `json:"updated_at"`
}

func (s *Service) ReadNoteContent(ctx context.Context, id string) (*NoteContent, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}
	notes := s.store.Notes()
	note, err := notes.GetNoteByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && note == nil {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err = identity.AuthorizeVault(ctx, s.store.Vaults(), note.VaultID); err != nil {
		return nil, err
	}
	rev, err := notes.GetLatestRevision(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &NoteContent{NoteID: id, RevisionID: rev.ID, Content: string(rev.Content), WordCount: rev.WordCount, ExtractionState: rev.ExtractionState, UpdatedAt: note.UpdatedAt}, nil
}
func (s *Service) ReadConcepts(ctx context.Context, id string, limit int, cursor string) ([]vaultdb.LibraryConcept, string, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), id); err != nil {
		return nil, "", err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	return s.store.Vaults().ListLibraryConcepts(ctx, id, limit, cursor)
}
