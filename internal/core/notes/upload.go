package notes

import (
	"context"
	"fmt"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/domain/model"
	noterules "github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
)

// UploadNotes processes a batch of notes uploaded from the client (maximum 50 notes per batch).
func (s *Service) UploadNotes(ctx context.Context, vaultID string, items []NoteUploadItem) ([]NoteUploadResult, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	if len(items) > 50 {
		return nil, fmt.Errorf("batch exceeds maximum of 50 notes")
	}

	if _, err := s.store.Vaults().GetVault(ctx, vaultID); err != nil {
		return nil, fmt.Errorf("vault not found: %w", err)
	}

	now := s.clock.Now().UnixMilli()
	results := make([]NoteUploadResult, 0, len(items))

	for _, item := range items {
		if err := learning.ValidateContent(item.Content); err != nil {
			results = append(results, NoteUploadResult{Status: "failed", Path: item.Path, Error: err.Error()})
			continue
		}
		if s.AdmitNote != nil && !noterules.ShouldIgnore(item.Content) {
			if err := s.AdmitNote(ctx, vaultID, item.Path, noterules.ExtractTitle(item.Path), item.Content); err != nil {
				results = append(results, NoteUploadResult{Status: "failed", Path: item.Path, Error: err.Error()})
				continue
			}
		}
		var res NoteUploadResult
		err := s.withVaultWrite(ctx, vaultID, func(scoped *Service) error {
			res = scoped.processNoteUpload(ctx, vaultID, item, now)
			if res.Status == "failed" {
				return fmt.Errorf("note persistence failed")
			}
			return nil
		})
		if err != nil {
			s.logger.ErrorContext(ctx, "note upload transaction failed", "operation", "sync_upload")
			res = NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
		} else if s.jobQueue != nil && (res.Status == "created" || res.Status == "updated") {
			s.jobQueue.Notify()
		}
		results = append(results, res)
	}

	return results, nil
}

func (s *Service) processNoteUpload(ctx context.Context, vaultID string, item NoteUploadItem, now int64) NoteUploadResult {
	if noterules.ShouldIgnore(item.Content) {
		return s.handleIgnoredNote(ctx, vaultID, item, now)
	}

	rawHash := item.RawHash
	if rawHash == "" {
		rawHash = noterules.RawHash(item.Content)
	}
	semanticHash := noterules.SemanticHash(item.Content)
	wordCount := noterules.WordCount(item.Content)
	minhash := noterules.MinHash(item.Content)
	title := noterules.ExtractTitle(item.Path)

	note, isNew, unchangedRes, err := s.resolveUploadNote(
		ctx, vaultID, item, rawHash, semanticHash, minhash, title, wordCount, now,
	)
	if unchangedRes != nil {
		return *unchangedRes
	}
	if err != nil {
		return NoteUploadResult{
			Status: "failed",
			Path:   item.Path,
			Error:  "failed to persist note",
		}
	}

	return s.commitNoteRevisionAndJob(
		ctx, vaultID, note, isNew, item, rawHash, semanticHash, wordCount, minhash, now,
	)
}

func (s *Service) handleIgnoredNote(ctx context.Context, vaultID string, item NoteUploadItem, now int64) NoteUploadResult {
	existing, _ := s.store.Notes().GetNoteByPath(ctx, vaultID, item.Path)
	noteID := s.idGen.NewID()
	if existing != nil {
		noteID = existing.ID
		existing.Lifecycle = string(model.LifecycleExcluded)
		existing.UpdatedAt = now
		if err := s.store.Notes().UpsertNote(ctx, existing); err != nil {
			return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
		}
	} else {
		note := &knowledge.Note{
			ID:             noteID,
			VaultID:        vaultID,
			Path:           item.Path,
			Title:          item.Path,
			Lifecycle:      string(model.LifecycleExcluded),
			Enrolled:       false,
			KnowledgeState: string(model.KnowledgeUnseen),
			Importance:     string(model.ImportanceSupporting),
			LastSeenAt:     now,
			UpdatedAt:      now,
		}
		if err := s.store.Notes().UpsertNote(ctx, note); err != nil {
			return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
		}
	}
	return NoteUploadResult{
		Status: "ignored",
		Path:   item.Path,
		NoteID: noteID,
	}
}

func (s *Service) resolveUploadNote(
	ctx context.Context,
	vaultID string,
	item NoteUploadItem,
	rawHash, semanticHash string,
	minhash []byte,
	title string,
	wordCount int,
	now int64,
) (*knowledge.Note, bool, *NoteUploadResult, error) {
	existingNote, _ := s.store.Notes().GetNoteByPath(ctx, vaultID, item.Path)
	if existingNote != nil {
		latestRev, err := s.store.Notes().GetLatestRevision(ctx, existingNote.ID)
		if err == nil && latestRev != nil {
			if latestRev.ClientMtime > item.Mtime && latestRev.RawHash != rawHash {
				return nil, false, &NoteUploadResult{
					Status:     "unchanged",
					Path:       item.Path,
					NoteID:     existingNote.ID,
					RevisionID: latestRev.ID,
					Error:      "conflict: client modification time is older than current revision",
				}, nil
			}

			if latestRev.SemanticHash == semanticHash && (latestRev.ExtractionState == string(model.ExtractionDone) || latestRev.ExtractionState == string(model.ExtractionSkipped)) {
				revID := s.idGen.NewID()
				rev := &knowledge.NoteRevision{
					ID:              revID,
					NoteID:          existingNote.ID,
					RawHash:         rawHash,
					SemanticHash:    semanticHash,
					WordCount:       wordCount,
					Minhash:         minhash,
					Content:         []byte(item.Content),
					ClientMtime:     item.Mtime,
					ObservedAt:      now,
					ExtractionState: string(model.ExtractionSkipped),
				}
				if err := s.store.Notes().InsertRevision(ctx, rev); err != nil {
					return nil, false, nil, err
				}
				if err := s.store.Notes().UpdateNoteCurrentRevision(ctx, existingNote.ID, revID, now); err != nil {
					return nil, false, nil, err
				}

				return nil, false, &NoteUploadResult{
					Status:     "unchanged",
					Path:       item.Path,
					NoteID:     existingNote.ID,
					RevisionID: revID,
				}, nil
			}
		}
		return existingNote, false, nil, nil
	}

	// Try to relink archived note via MinHash Jaccard >= 0.80
	archivedNote, sim, err := s.store.Notes().FindArchivedByMinHash(ctx, vaultID, minhash, 0.80)
	if err == nil && archivedNote != nil {
		s.logger.Info("relinking archived note via minhash", "note_id", archivedNote.ID, "similarity", sim)
		archivedNote.Path = item.Path
		archivedNote.Title = title
		archivedNote.Lifecycle = string(model.LifecycleActive)
		archivedNote.ArchivedAt = nil
		archivedNote.UpdatedAt = now
		return archivedNote, false, nil, nil
	}

	enrolled := false
	if item.Enrolled != nil {
		enrolled = *item.Enrolled
	}
	newNote := &knowledge.Note{
		ID:             s.idGen.NewID(),
		VaultID:        vaultID,
		Path:           item.Path,
		Title:          title,
		Lifecycle:      string(model.LifecycleActive),
		Enrolled:       enrolled,
		KnowledgeState: string(model.KnowledgeUnseen),
		Importance:     string(model.ImportanceSupporting),
		LastSeenAt:     now,
		UpdatedAt:      now,
	}
	return newNote, true, nil, nil
}

func (s *Service) commitNoteRevisionAndJob(
	ctx context.Context,
	vaultID string,
	note *knowledge.Note,
	isNew bool,
	item NoteUploadItem,
	rawHash, semanticHash string,
	wordCount int,
	minhash []byte,
	now int64,
) NoteUploadResult {
	if item.Enrolled != nil {
		note.Enrolled = *item.Enrolled
	}
	note.Lifecycle = string(model.LifecycleActive)
	note.LastSeenAt = now
	note.UpdatedAt = now

	revID := s.idGen.NewID()
	rev := &knowledge.NoteRevision{
		ID:              revID,
		NoteID:          note.ID,
		RawHash:         rawHash,
		SemanticHash:    semanticHash,
		WordCount:       wordCount,
		Minhash:         minhash,
		Content:         []byte(item.Content),
		ClientMtime:     item.Mtime,
		ObservedAt:      now,
		ExtractionState: string(model.ExtractionPending),
	}

	if s.store.Tx() == nil || s.jobQueue == nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "durable processing unavailable"}
	}
	if err := s.store.Notes().UpsertNote(ctx, note); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}
	if err := s.store.Notes().InsertRevision(ctx, rev); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}
	if err := s.store.Notes().UpdateNoteCurrentRevision(ctx, note.ID, revID, now); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}
	payload := ExtractNoteJobPayload{NoteID: note.ID, RevisionID: revID, VaultID: vaultID}
	if err := s.jobQueue.EnqueueTx(ctx, s.store.Jobs(), "extract_note", model.JobPriorityBackground, payload, fmt.Sprintf("extract:%s:%s", note.ID, revID), ExtractionQuietPeriod); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}

	status := "updated"
	if isNew {
		status = "created"
	}
	return NoteUploadResult{
		Status:     status,
		Path:       item.Path,
		NoteID:     note.ID,
		RevisionID: revID,
	}
}
