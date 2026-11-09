// Package notes coordinates note synchronization, CouchDB changes projection, and semantic reconciliation.
package notes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/knowledge/notes/document"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// ConsumeChanges applies a batch of CouchDB _changes to the PostgreSQL knowledge base.
// It verifies the replication sequence, updates documents within a locked vault transaction,
// and saves the new CouchDB sequence checkpoint atomically.
func (s *Service) ConsumeChanges(ctx context.Context, vault, since string, batch couchdb.Changes) (resultErr error) {
	ctx, finish := telemetry.Start(ctx, "notes.consume_changes")
	defer func() { finish(resultErr) }()
	return s.withVaultWrite(ctx, vault, func(scoped *Service) error {
		repo := scoped.store.Notes()
		current, err := repo.Checkpoint(ctx, vault)
		if err != nil {
			return err
		}
		if since == "" {
			since = "0"
		}
		if current != since {
			return nil
		}
		if len(batch.LastSeq) == 0 {
			return fmt.Errorf("CouchDB returned no sequence")
		}
		now := scoped.clock.Now().UnixMilli()
		for _, change := range batch.Results {
			if !couchdb.ValidPath(change.ID) {
				continue
			}
			doc := change.Doc
			doc.ID = change.ID
			doc.Deleted = change.Deleted || doc.Deleted
			if err := scoped.projectDocument(ctx, vault, doc, now); err != nil {
				return err
			}
		}
		return repo.SaveCheckpoint(ctx, vault, string(batch.LastSeq))
	})
}

// projectDocument maps a single CouchDB document mutation or deletion into the notes relational store.
// It detects file moves, archives deleted notes, and invokes ingestDocument when content changes.
func (s *Service) projectDocument(ctx context.Context, vault string, doc couchdb.Document, now int64) error {
	repo := s.store.Notes()
	previousRev, previousID, err := repo.PreviousDocument(ctx, vault, doc.ID)
	if err != nil {
		return err
	}
	if previousRev == doc.Rev {
		return nil
	}
	noteID := previousID
	if doc.Deleted && noteID != "" {
		if err := repo.ArchiveDocument(ctx, vault, doc.ID, noteID, now); err != nil {
			return err
		}
	}
	if !doc.Deleted {
		if doc.NoteID == "" || len(doc.NoteID) > 128 || len(doc.Content) > couchdb.MaxNoteBytes {
			return fmt.Errorf("invalid CouchDB document")
		}
		hash := sha256.Sum256([]byte(vault + "\x00" + doc.NoteID))
		noteID = hex.EncodeToString(hash[:])
		note, err := s.store.Notes().GetNoteByID(ctx, noteID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if note != nil && note.Path != doc.ID {
			if err := repo.MoveDocument(ctx, vault, doc.ID, noteID, now); err != nil {
				return err
			}
		}
		if noteID, err = s.ingestDocument(ctx, vault, doc.ID, doc.Content, document.RawHash(doc.Content), noteID, now); err != nil {
			return err
		}
	}
	return repo.SaveDocument(ctx, vault, doc.ID, doc.Rev, noteID)
}

// Checkpoint returns the last recorded sequence checkpoint for the given vault.
func (s *Service) Checkpoint(ctx context.Context, vault string) (string, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vault); err != nil {
		return "", err
	}
	return s.store.Notes().Checkpoint(ctx, vault)
}
