package worker_test

import (
	"encoding/json"
	"testing"

	learning "github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
	"github.com/aleemkin/reka-core/internal/testkit/fakes"
	"github.com/aleemkin/reka-core/internal/worker"
)

// One persisted workflow covers extraction, scheduling and reconciliation of a
// subsequent upload. Pure matching decisions remain in domain/notes tests.
func TestIngestionCreatesAndReconcilesConcepts(t *testing.T) {
	database := testdb.Open(t)
	fixture := testkit.NewLearning(t, database)
	fixture.Note.Importance = "supporting"
	fixture.Revision.Content = []byte("# Organelles\nMitochondria generate ATP chemical energy for the cell. The nucleus stores DNA genetic material.")
	fixture.BuildNote()
	ctx, repositories := fixture.Context, fixture.Store
	queue := jobs.NewJobQueue(repositories.Jobs())
	fake := fakes.NewFakeProvider()
	service := worker.NewService(worker.Config{Store: repositories, LLMProvider: fake, ModelFast: "model-fast", Clock: model.RealClock{}, IDGen: model.NewULIDGen(), JobQueue: queue})
	extracted := []learning.ExtractedConcept{
		{Key: "mitochondria-energy", Title: "Mitochondria Function", Statement: "Mitochondria generate ATP chemical energy for the cell.", Kind: "mechanism", Importance: "core", KeyTerms: []learning.KeyTerm{{Term: "ATP"}}, Anchors: []learning.AnchorQuote{{HeadingPath: []string{"Organelles"}, Quote: "Mitochondria generate ATP"}}},
		{Key: "nucleus", Title: "Nucleus Function", Statement: "The nucleus stores DNA genetic material.", Kind: "definition", Importance: "core", KeyTerms: []learning.KeyTerm{{Term: "DNA"}}, Anchors: []learning.AnchorQuote{{HeadingPath: []string{"Organelles"}, Quote: "The nucleus stores DNA"}}},
	}
	extract := func(revisionID string) {
		t.Helper()
		response, err := json.Marshal(learning.ExtractionResponse{Concepts: extracted})
		if err != nil {
			t.Fatal(err)
		}
		fake.SetResponse("extract_note", response)
		payload, err := json.Marshal(sync.ExtractNoteJobPayload{NoteID: fixture.Note.ID, RevisionID: revisionID, VaultID: fixture.Vault.ID})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.HandleExtractNote(ctx, payload); err != nil {
			t.Fatal(err)
		}
	}
	extract(fixture.Revision.ID)
	concepts, err := repositories.Concepts().GetConceptsByNoteID(ctx, fixture.Note.ID)
	if err != nil || len(concepts) != 2 {
		t.Fatalf("initial concepts: %+v %v", concepts, err)
	}
	ids := map[string]string{}
	for _, concept := range concepts {
		ids[concept.Concept.Key] = concept.Concept.ID
		schedule, err := repositories.Concepts().GetSchedule(ctx, concept.Concept.ID)
		if err != nil || schedule == nil || schedule.State != "new" {
			t.Fatalf("initial schedule: %+v %v", schedule, err)
		}
	}
	if ids["mitochondria-energy"] == "" || ids["nucleus"] == "" {
		t.Fatalf("extracted identities: %v", ids)
	}
	var jobCount int
	if err := database.Reader().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind='generate_questions'").Scan(&jobCount); err != nil || jobCount != 2 {
		t.Fatalf("question jobs=%d error=%v", jobCount, err)
	}

	// A real second upload must version the retained concept and retire the
	// concept removed from the changed section, without changing its identity.
	syncService := sync.NewService(database, repositories.Vaults(), repositories.Notes(), queue, model.NewULIDGen(), model.RealClock{}, nil)
	uploads, err := syncService.UploadNotes(ctx, fixture.Vault.ID, []sync.NoteUploadItem{{Path: fixture.Note.Path, Content: "# Organelles\nMitochondria generate ATP chemical energy for eukaryotic cells.", Mtime: fixture.Revision.ClientMtime + 1}})
	if err != nil || len(uploads) != 1 || uploads[0].RevisionID == "" || uploads[0].RevisionID == fixture.Revision.ID {
		t.Fatalf("updated upload: %+v %v", uploads, err)
	}
	matchKey := "mitochondria-energy"
	extracted = extracted[:1]
	extracted[0].MatchKey = &matchKey
	extracted[0].Statement = "Mitochondria generate ATP chemical energy for eukaryotic cells."
	extract(uploads[0].RevisionID)
	version, err := repositories.Concepts().GetLatestConceptVersion(ctx, ids[matchKey])
	if err != nil || version == nil || version.Version != 2 || version.Statement != extracted[0].Statement || version.SourceRevisionID != uploads[0].RevisionID {
		t.Fatalf("reconciled version: %+v %v", version, err)
	}
	retired, err := repositories.Concepts().GetConceptByID(ctx, ids["nucleus"])
	if err != nil || retired == nil || retired.Status != "retired" {
		t.Fatalf("retired concept: %+v %v", retired, err)
	}
	revision, err := repositories.Notes().GetLatestRevision(ctx, fixture.Note.ID)
	if err != nil || revision == nil || revision.ExtractionState != "done" {
		t.Fatalf("extracted revision: %+v %v", revision, err)
	}
}
