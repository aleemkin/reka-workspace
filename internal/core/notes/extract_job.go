package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/aleemkin/reka/internal/contracts/learning"
	noterules "github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/system"
)

// ExtractionDied marks a note's extraction failed once its job gives up, so
// clients can offer a retry.
func (worker *ExtractionWorker) ExtractionDied(ctx context.Context, job system.Job) {
	var req ExtractNoteJobPayload
	if json.Unmarshal(job.Payload, &req) != nil || req.NoteID == "" || req.RevisionID == "" {
		return
	}
	if err := worker.store.Notes().MarkExtractionFailed(ctx, req.NoteID, req.RevisionID); err != nil {
		slog.ErrorContext(ctx, "recording failed extraction", "job_id", job.ID, "error", err)
	}
}

// HandleExtractNote processes a complete source document, invokes LLM concept extraction,
// reconciles with existing concept versions, and triggers downstream question generation.
func (worker *ExtractionWorker) HandleExtractNote(ctx context.Context, payload []byte) error {
	var req ExtractNoteJobPayload
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling extract_note payload: %w", err)
	}

	if committed, err := jobs.DomainCommitted(ctx, worker.store.Jobs()); err != nil {
		return err
	} else if committed {
		return nil
	}

	note, err := worker.store.Notes().GetNoteByID(ctx, req.NoteID)
	if err != nil || note == nil {
		return fmt.Errorf("note not found: %s", req.NoteID)
	}

	if req.VaultID != "" && req.VaultID != note.VaultID {
		return fmt.Errorf("extraction vault does not match note")
	}
	var rev *knowledge.NoteRevision
	if req.RevisionID != "" {
		rev, err = worker.store.Notes().GetRevisionByID(ctx, req.RevisionID)
	}
	if req.RevisionID != "" && (err != nil || rev == nil) {
		return fmt.Errorf("requested revision not found")
	}
	if rev == nil {
		rev, err = worker.store.Notes().GetLatestRevision(ctx, req.NoteID)
	}
	if err != nil || rev == nil {
		return fmt.Errorf("revision not found for note: %s", req.NoteID)
	}

	if rev.NoteID != note.ID {
		return fmt.Errorf("revision does not belong to note")
	}
	if note.CurrentRevisionID == nil || *note.CurrentRevisionID != rev.ID {
		return nil
	}
	content := string(rev.Content)

	ctx, err = llm.WithTaskContext(ctx, worker.store.Vaults(), note.VaultID, "extract:"+rev.ID)
	if err != nil {
		return err
	}

	existingWithVersions, err := worker.store.Concepts().GetConceptsByNoteID(ctx, note.ID)
	if err != nil {
		return fmt.Errorf("loading existing concepts: %w", err)
	}
	var existingRefs []learning.ExistingConceptRef
	for _, item := range existingWithVersions {
		if item.Version != nil && item.Concept.Status == "active" {
			existingRefs = append(existingRefs, learning.ExistingConceptRef{
				Key:       item.Concept.Key,
				Title:     item.Version.Title,
				Statement: item.Version.Statement,
			})
		}
	}

	extractResp, err := worker.llmProvider.ExtractConcepts(ctx, note.Title, content, existingRefs)
	if err != nil {
		return fmt.Errorf("extracting concepts: %w", err)
	}

	extractedInfos := make([]noterules.ExtractedConceptInfo, len(extractResp.Concepts))
	for i, c := range extractResp.Concepts {
		keyTermsJSON, _ := json.Marshal(c.KeyTerms)
		anchorsJSON, _ := json.Marshal(c.Anchors)
		extractedInfos[i] = noterules.ExtractedConceptInfo{
			MatchKey:             c.MatchKey,
			Generation:           c.Generation,
			InitialQuestion:      c.InitialQuestion,
			MissingPrerequisites: c.MissingPrerequisites,
			Key:                  c.Key,
			Title:                c.Title,
			Statement:            c.Statement,
			Kind:                 c.Kind,
			Importance:           c.Importance,
			KeyTerms:             string(keyTermsJSON),
			Anchors:              string(anchorsJSON),
			SourceRevisionID:     rev.ID,
		}
	}

	_, err = worker.reconciler.ApplyExtractionResults(ctx, note.ID, extractedInfos, rev.ID)
	if err != nil {
		return fmt.Errorf("applying concept reconciliation: %w", err)
	}

	return nil
}
