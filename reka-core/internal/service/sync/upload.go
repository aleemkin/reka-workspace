package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/aleemkin/reka-core/internal/identity"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/domain/notes"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// UploadNotes processes a batch of notes uploaded from the client (maximum 50 notes per batch).
func (s *Service) UploadNotes(ctx context.Context, vaultID string, items []NoteUploadItem) ([]NoteUploadResult, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	if len(items) > 50 {
		return nil, fmt.Errorf("batch exceeds maximum of 50 notes")
	}

	if _, err := s.vaultRepo.GetVault(ctx, vaultID); err != nil {
		return nil, fmt.Errorf("vault not found: %w", err)
	}

	now := s.clock.Now().UnixMilli()
	results := make([]NoteUploadResult, 0, len(items))

	for _, item := range items {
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
	if notes.ShouldIgnore(item.Content) {
		return s.handleIgnoredNote(ctx, vaultID, item, now)
	}

	rawHash := item.RawHash
	if rawHash == "" {
		rawHash = notes.RawHash(item.Content)
	}
	semanticHash := notes.SemanticHash(item.Content)
	wordCount := notes.WordCount(item.Content)
	minhash := notes.MinHash(item.Content)
	sectionsList := notes.ParseSections(item.Content)
	sectionsJSON, _ := json.Marshal(sectionsList)
	title := notes.ExtractTitle(item.Content, item.Path)

	card, isNew, unchangedRes, err := s.resolveUploadCard(
		ctx, vaultID, item, rawHash, semanticHash, minhash, title, wordCount, sectionsJSON, now,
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
		ctx, vaultID, card, isNew, item, rawHash, semanticHash, wordCount, minhash, sectionsJSON, now,
	)
}

func (s *Service) handleIgnoredNote(ctx context.Context, vaultID string, item NoteUploadItem, now int64) NoteUploadResult {
	existing, _ := s.cardRepo.GetCardByPath(ctx, vaultID, item.Path)
	cardID := s.idGen.NewID()
	if existing != nil {
		cardID = existing.ID
		existing.Lifecycle = string(model.LifecycleExcluded)
		existing.UpdatedAt = now
		if err := s.cardRepo.UpsertCard(ctx, existing); err != nil {
			return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
		}
	} else {
		card := &knowledge.Card{
			ID:             cardID,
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
		if err := s.cardRepo.UpsertCard(ctx, card); err != nil {
			return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
		}
	}
	return NoteUploadResult{
		Status: "ignored",
		Path:   item.Path,
		CardID: cardID,
	}
}

func (s *Service) resolveUploadCard(
	ctx context.Context,
	vaultID string,
	item NoteUploadItem,
	rawHash, semanticHash string,
	minhash []byte,
	title string,
	wordCount int,
	sectionsJSON []byte,
	now int64,
) (*knowledge.Card, bool, *NoteUploadResult, error) {
	existingCard, _ := s.cardRepo.GetCardByPath(ctx, vaultID, item.Path)
	if existingCard != nil {
		latestRev, err := s.cardRepo.GetLatestRevision(ctx, existingCard.ID)
		if err == nil && latestRev != nil {
			if latestRev.ClientMtime > item.Mtime && latestRev.RawHash != rawHash {
				return nil, false, &NoteUploadResult{
					Status:     "unchanged",
					Path:       item.Path,
					CardID:     existingCard.ID,
					RevisionID: latestRev.ID,
					Error:      "conflict: client modification time is older than current revision",
				}, nil
			}

			if latestRev.SemanticHash == semanticHash {
				revID := s.idGen.NewID()
				rev := &knowledge.CardRevision{
					ID:              revID,
					CardID:          existingCard.ID,
					RawHash:         rawHash,
					SemanticHash:    semanticHash,
					WordCount:       wordCount,
					Minhash:         minhash,
					Sections:        string(sectionsJSON),
					Content:         []byte(item.Content),
					ClientMtime:     item.Mtime,
					ObservedAt:      now,
					ExtractionState: string(model.ExtractionSkipped),
				}
				if err := s.cardRepo.InsertRevision(ctx, rev); err != nil {
					return nil, false, nil, err
				}
				if err := s.cardRepo.UpdateCardCurrentRevision(ctx, existingCard.ID, revID, now); err != nil {
					return nil, false, nil, err
				}

				return nil, false, &NoteUploadResult{
					Status:     "unchanged",
					Path:       item.Path,
					CardID:     existingCard.ID,
					RevisionID: revID,
				}, nil
			}
		}
		return existingCard, false, nil, nil
	}

	// Try to relink archived card via MinHash Jaccard >= 0.80
	archivedCard, sim, err := s.cardRepo.FindArchivedByMinHash(ctx, vaultID, minhash, 0.80)
	if err == nil && archivedCard != nil {
		s.logger.Info("relinking archived card via minhash", "card_id", archivedCard.ID, "similarity", sim)
		archivedCard.Path = item.Path
		archivedCard.Title = title
		archivedCard.Lifecycle = string(model.LifecycleActive)
		archivedCard.ArchivedAt = nil
		archivedCard.UpdatedAt = now
		return archivedCard, false, nil, nil
	}

	enrolled := false
	if item.Enrolled != nil {
		enrolled = *item.Enrolled
	}
	newCard := &knowledge.Card{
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
	return newCard, true, nil, nil
}

func (s *Service) commitNoteRevisionAndJob(
	ctx context.Context,
	vaultID string,
	card *knowledge.Card,
	isNew bool,
	item NoteUploadItem,
	rawHash, semanticHash string,
	wordCount int,
	minhash []byte,
	sectionsJSON []byte,
	now int64,
) NoteUploadResult {
	if item.Enrolled != nil {
		card.Enrolled = *item.Enrolled
	}
	card.Lifecycle = string(model.LifecycleActive)
	card.LastSeenAt = now
	card.UpdatedAt = now

	revID := s.idGen.NewID()
	rev := &knowledge.CardRevision{
		ID:              revID,
		CardID:          card.ID,
		RawHash:         rawHash,
		SemanticHash:    semanticHash,
		WordCount:       wordCount,
		Minhash:         minhash,
		Sections:        string(sectionsJSON),
		Content:         []byte(item.Content),
		ClientMtime:     item.Mtime,
		ObservedAt:      now,
		ExtractionState: string(model.ExtractionPending),
	}

	if s.tx == nil || s.jobQueue == nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "durable processing unavailable"}
	}
	if err := s.cardRepo.UpsertCard(ctx, card); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}
	if err := s.cardRepo.InsertRevision(ctx, rev); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}
	if err := s.cardRepo.UpdateCardCurrentRevision(ctx, card.ID, revID, now); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}
	payload := ExtractCardJobPayload{CardID: card.ID, RevisionID: revID, VaultID: vaultID}
	if err := s.jobQueue.EnqueueTx(ctx, s.jobQueue.Repo.WithTx(s.tx), "extract_card", model.JobPriorityBackground, payload, fmt.Sprintf("extract:%s:%s", card.ID, revID), 10*time.Second); err != nil {
		return NoteUploadResult{Status: "failed", Path: item.Path, Error: "failed to persist note"}
	}

	status := "updated"
	if isNew {
		status = "created"
	}
	return NoteUploadResult{
		Status:     status,
		Path:       item.Path,
		CardID:     card.ID,
		RevisionID: revID,
	}
}
