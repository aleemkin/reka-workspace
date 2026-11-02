package worker

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aleemkin/reka-core/internal/domain/notes"
	"github.com/aleemkin/reka-core/internal/llm/tasks"
	"github.com/aleemkin/reka-core/internal/service/reconcile"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// IngestionWorker handles asynchronous note concept extraction and edit reconciliation.
// (Job kind: "extract_note").
type IngestionWorker struct {
	svc *Service
}

// NewIngestionWorker creates a new IngestionWorker.
func NewIngestionWorker(svc *Service) *IngestionWorker {
	return &IngestionWorker{svc: svc}
}

// Handle processes an extract_note job payload.
func (worker *IngestionWorker) Handle(ctx context.Context, payload []byte) error {
	return worker.HandleExtractNote(ctx, payload)
}

// HandleExtractNote processes note markdown, invokes LLM concept extraction,
// reconciles with existing concept versions, and triggers downstream question generation.
func (worker *IngestionWorker) HandleExtractNote(ctx context.Context, payload []byte) error {
	var req struct {
		NoteID     string `json:"note_id"`
		RevisionID string `json:"revision_id"`
		VaultID    string `json:"vault_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling extract_note payload: %w", err)
	}

	if committed, err := worker.svc.domainCommitted(ctx); err != nil {
		return err
	} else if committed {
		return nil
	}

	note, err := worker.svc.noteRepo.GetNoteByID(ctx, req.NoteID)
	if err != nil || note == nil {
		return fmt.Errorf("note not found: %s", req.NoteID)
	}

	if req.VaultID != "" && req.VaultID != note.VaultID {
		return fmt.Errorf("extraction vault does not match note")
	}
	var rev *knowledge.NoteRevision
	if req.RevisionID != "" {
		rev, err = worker.svc.noteRepo.GetRevisionByID(ctx, req.RevisionID)
	}
	if req.RevisionID != "" && (err != nil || rev == nil) {
		return fmt.Errorf("requested revision not found")
	}
	if rev == nil {
		rev, err = worker.svc.noteRepo.GetLatestRevision(ctx, req.NoteID)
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
	rawMarkdown := string(rev.Content)
	parsedSections := notes.ParseSections(rawMarkdown)
	sections := make([]tasks.SectionInput, len(parsedSections))
	for i, sec := range parsedSections {
		sections[i] = tasks.SectionInput{
			HeadingPath: sec.HeadingPath,
			Content:     sec.Content,
		}
	}

	ctx, err = worker.svc.invocation(ctx, note.VaultID, "extract:"+rev.ID)
	if err != nil {
		return err
	}
	modelName := worker.svc.modelFor(ctx)
	if modelName == "" {
		modelName = "gemini-flash-lite-latest"
	}

	existingWithVersions, err := worker.svc.conceptRepo.GetConceptsByNoteID(ctx, note.ID)
	if err != nil {
		return fmt.Errorf("loading existing concepts: %w", err)
	}
	var existingRefs []tasks.ExistingConceptRef
	for _, item := range existingWithVersions {
		if item.Version != nil && item.Concept.Status == "active" {
			existingRefs = append(existingRefs, tasks.ExistingConceptRef{
				Key:       item.Concept.Key,
				Title:     item.Version.Title,
				Statement: item.Version.Statement,
			})
		}
	}

	extractResp, err := tasks.ExtractConcepts(ctx, worker.svc.llmProvider, modelName, note.Title, sections, existingRefs)
	if err != nil {
		return fmt.Errorf("extracting concepts: %w", err)
	}

	reconciler := worker.svc.getReconcileService()
	extractedInfos := make([]notes.ExtractedConceptInfo, len(extractResp.Concepts))
	for i, c := range extractResp.Concepts {
		keyTermsJSON, _ := json.Marshal(c.KeyTerms)
		anchorsJSON, _ := json.Marshal(c.Anchors)
		section := ""
		if len(c.Anchors) > 0 && len(c.Anchors[0].HeadingPath) > 0 {
			section = c.Anchors[0].HeadingPath[len(c.Anchors[0].HeadingPath)-1]
		}
		extractedInfos[i] = notes.ExtractedConceptInfo{
			MatchKey:         c.MatchKey,
			Key:              c.Key,
			Title:            c.Title,
			Statement:        c.Statement,
			Kind:             c.Kind,
			Importance:       c.Importance,
			KeyTerms:         string(keyTermsJSON),
			Anchors:          string(anchorsJSON),
			Section:          section,
			SourceRevisionID: rev.ID,
		}
	}

	changedSections := make([]string, len(parsedSections))
	for i, sec := range parsedSections {
		if len(sec.HeadingPath) > 0 {
			changedSections[i] = sec.HeadingPath[len(sec.HeadingPath)-1]
		}
	}

	_, err = reconciler.ApplyExtractionResults(ctx, note.ID, extractedInfos, changedSections, rev.ID)
	if err != nil {
		return fmt.Errorf("applying concept reconciliation: %w", err)
	}

	return nil
}

func (service *Service) getReconcileService() *reconcile.Service {
	if service.reconcileSvc != nil {
		return service.reconcileSvc
	}
	return reconcile.NewService(
		service.evalRepo.DB(),
		service.conceptRepo,
		service.noteRepo,
		service.jobQueue,
		service.idGen,
		service.clock,
		nil,
	)
}
