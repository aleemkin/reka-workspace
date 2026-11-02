package reconcile_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/domain/notes"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/reconcile"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
)

func TestReconciliationService(t *testing.T) {
	database := testdb.Open(t)
	fixture := testkit.NewLearning(t, database).BuildNote()
	ctx, noteID := fixture.Context, fixture.Note.ID
	conceptRepo := fixture.Store.Concepts()
	reconSvc := reconcile.NewService(database, conceptRepo, fixture.Store.Notes(),
		jobs.NewJobQueue(fixture.Store.Jobs()), model.NewULIDGen(), model.RealClock{}, nil)

	// 2. Initial extraction with 2 concepts
	initialExtracted := []notes.ExtractedConceptInfo{
		{
			Title:      "Mitochondria Function",
			Statement:  "Mitochondria generate ATP chemical energy for the cell.",
			Kind:       "mechanism",
			Importance: "core",
			KeyTerms:   `[{"term":"ATP"}]`,
			Anchors:    `[]`,
			Section:    "Organelles",
		},
		{
			Title:      "Nucleus Function",
			Statement:  "The nucleus stores DNA genetic material.",
			Kind:       "definition",
			Importance: "core",
			KeyTerms:   `[{"term":"DNA"}]`,
			Anchors:    `[]`,
			Section:    "Organelles",
		},
	}

	res1, err := reconSvc.ApplyExtractionResults(ctx, noteID, initialExtracted, []string{"Organelles"})
	if err != nil {
		t.Fatalf("ApplyExtractionResults initial: %v", err)
	}
	if len(res1.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(res1.Items))
	}
	if res1.Items[0].Action != notes.ActionCreateNew || res1.Items[1].Action != notes.ActionCreateNew {
		t.Errorf("expected both items to be ActionCreateNew")
	}

	// Verify schedules exist
	concepts, err := conceptRepo.GetConceptsByNoteID(ctx, noteID)
	if err != nil || len(concepts) != 2 {
		t.Fatalf("expected 2 concepts in repo, got %d (err: %v)", len(concepts), err)
	}
	sched1, err := conceptRepo.GetSchedule(ctx, concepts[0].Concept.ID)
	if err != nil || sched1 == nil {
		t.Fatalf("expected schedule for concept 0: %v", err)
	}
	if sched1.State != string(model.StateNew) {
		t.Errorf("schedule state = %q, want new", sched1.State)
	}

	// 3. Subsequent extraction: minor change to concept 0, concept 1 missing -> retired!
	matchKey0 := concepts[0].Concept.Key
	secondExtracted := []notes.ExtractedConceptInfo{
		{
			MatchKey:   &matchKey0,
			Title:      "Mitochondria Function",
			Statement:  "Mitochondria generate ATP chemical energy for eukaryotic cells.", // Minor change
			Kind:       "mechanism",
			Importance: "core",
			KeyTerms:   `[{"term":"ATP"}]`,
			Anchors:    `[]`,
			Section:    "Organelles",
		},
	}

	res2, err := reconSvc.ApplyExtractionResults(ctx, noteID, secondExtracted, []string{"Organelles"})
	if err != nil {
		t.Fatalf("ApplyExtractionResults 2: %v", err)
	}
	if len(res2.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(res2.Items))
	}
	if res2.Items[0].Action != notes.ActionUpdate {
		t.Errorf("expected ActionUpdate, got %v", res2.Items[0].Action)
	}
	if len(res2.RetiredIDs) != 1 || res2.RetiredIDs[0] != concepts[1].Concept.ID {
		t.Errorf("expected concept 1 retired, got %v", res2.RetiredIDs)
	}

	// Verify concept 1 is retired in repo
	c1, err := conceptRepo.GetConceptByID(ctx, concepts[1].Concept.ID)
	if err != nil || c1 == nil {
		t.Fatalf("failed to get concept 1: %v", err)
	}
	if c1.Status != string(model.ConceptRetired) {
		t.Errorf("concept 1 status = %q, want retired", c1.Status)
	}

	// Verify concept 0 has version 2
	latestVer, err := conceptRepo.GetLatestConceptVersion(ctx, concepts[0].Concept.ID)
	if err != nil || latestVer == nil {
		t.Fatalf("failed to get latest version: %v", err)
	}
	if latestVer.Version != 2 {
		t.Errorf("concept 0 version = %d, want 2", latestVer.Version)
	}
}
