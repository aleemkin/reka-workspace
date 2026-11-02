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
// (Job kind: "extract_card" / "ingest_note").
type IngestionWorker struct {
	svc *Service
}

// NewIngestionWorker creates a new IngestionWorker.
func NewIngestionWorker(svc *Service) *IngestionWorker {
	return &IngestionWorker{svc: svc}
}

// Handle processes an extract_card / ingest_note job payload.
func (w *IngestionWorker) Handle(ctx context.Context, payload []byte) error {
	return w.HandleExtractCard(ctx, payload)
}

// HandleExtractCard processes note markdown, invokes LLM concept extraction,
// reconciles with existing concept versions, and triggers downstream prompt generation.
func (w *IngestionWorker) HandleExtractCard(ctx context.Context, payload []byte) error {
	var req struct {
		CardID     string `json:"card_id"`
		RevisionID string `json:"revision_id"`
		VaultID    string `json:"vault_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling extract_card payload: %w", err)
	}

	if committed, err := w.svc.domainCommitted(ctx); err != nil {
		return err
	} else if committed {
		return nil
	}

	card, err := w.svc.cardRepo.GetCardByID(ctx, req.CardID)
	if err != nil || card == nil {
		return fmt.Errorf("card not found: %s", req.CardID)
	}

	if req.VaultID != "" && req.VaultID != card.VaultID {
		return fmt.Errorf("extraction vault does not match card")
	}
	var rev *knowledge.CardRevision
	if req.RevisionID != "" {
		rev, err = w.svc.cardRepo.GetRevisionByID(ctx, req.RevisionID)
	}
	if req.RevisionID != "" && (err != nil || rev == nil) {
		return fmt.Errorf("requested revision not found")
	}
	if rev == nil {
		rev, err = w.svc.cardRepo.GetLatestRevision(ctx, req.CardID)
	}
	if err != nil || rev == nil {
		return fmt.Errorf("revision not found for card: %s", req.CardID)
	}

	if rev.CardID != card.ID {
		return fmt.Errorf("revision does not belong to card")
	}
	if card.CurrentRevisionID == nil || *card.CurrentRevisionID != rev.ID {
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

	ctx, err = w.svc.invocation(ctx, card.VaultID, "extract:"+rev.ID)
	if err != nil {
		return err
	}
	modelName := w.svc.modelFor(ctx)
	if modelName == "" {
		modelName = "gemini-flash-lite-latest"
	}

	existingWithVersions, err := w.svc.conceptRepo.GetConceptsByCardID(ctx, card.ID)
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

	extractResp, err := tasks.ExtractConcepts(ctx, w.svc.llmProvider, modelName, card.Title, sections, existingRefs)
	if err != nil {
		return fmt.Errorf("extracting concepts: %w", err)
	}

	reconciler := w.svc.getReconcileService()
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

	_, err = reconciler.ApplyExtractionResults(ctx, card.ID, extractedInfos, changedSections, rev.ID)
	if err != nil {
		return fmt.Errorf("applying concept reconciliation: %w", err)
	}

	return nil
}

func (s *Service) getReconcileService() *reconcile.Service {
	if s.reconcileSvc != nil {
		return s.reconcileSvc
	}
	return reconcile.NewService(
		s.evalRepo.DB(),
		s.conceptRepo,
		s.cardRepo,
		s.jobQueue,
		s.idGen,
		s.clock,
		nil,
	)
}
