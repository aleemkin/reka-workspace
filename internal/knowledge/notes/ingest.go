package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/knowledge/notes/document"
	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	"github.com/aleemkin/reka/internal/model"
)

func (s *Service) ingestDocument(ctx context.Context, vault, path, content, hash, noteID string, now int64) (string, error) {
	if s.store.Tx() == nil || s.jobQueue == nil {
		return "", errors.New("durable processing unavailable")
	}
	repo := s.store.Notes()
	note, err := repo.GetNoteByPath(ctx, vault, path)
	if errors.Is(err, sql.ErrNoRows) {
		if noteID == "" {
			noteID = s.idGen.NewID()
		}
		note = &knowledge.Note{ID: noteID, VaultID: vault, Path: path,
			Enrolled: true, KnowledgeState: "unseen", Importance: "supporting"}
	} else if err != nil {
		return "", err
	}
	note.Title, note.Lifecycle = document.ExtractTitle(path), "active"
	note.ArchivedAt, note.LastSeenAt, note.UpdatedAt = nil, now, now
	state := "pending"
	if document.ShouldIgnore(content) {
		note.Lifecycle, state = "excluded", "skipped"
	}
	semantic := document.SemanticHash(content)
	if note.CurrentRevisionID != nil {
		previous, err := repo.GetLatestRevision(ctx, note.ID)
		if err != nil {
			return "", err
		}
		if previous.RawHash == hash {
			return note.ID, repo.UpsertNote(ctx, note)
		}
		if state != "skipped" && previous.SemanticHash == semantic && (previous.ExtractionState == "done" || previous.ExtractionState == "skipped") {
			state = "skipped"
		}
	}
	revision := &knowledge.NoteRevision{ID: s.idGen.NewID(), NoteID: note.ID, RawHash: hash,
		SemanticHash: semantic, WordCount: document.WordCount(content), Content: []byte(content),
		ObservedAt: now, ExtractionState: state}
	if err := repo.UpsertNote(ctx, note); err != nil {
		return "", err
	}
	if err := repo.InsertRevision(ctx, revision); err != nil {
		return "", err
	}
	if err := repo.UpdateNoteCurrentRevision(ctx, note.ID, revision.ID, now); err != nil {
		return "", err
	}
	if state == "pending" {
		payload := extract.Job{NoteID: note.ID, RevisionID: revision.ID, VaultID: vault}
		if err := s.jobQueue.EnqueueTx(ctx, s.store.Jobs(), "extract_note", model.JobPriorityBackground,
			payload, fmt.Sprintf("extract:%s:%s", note.ID, revision.ID), ExtractionQuietPeriod); err != nil {
			return "", err
		}
	}
	return note.ID, nil
}
