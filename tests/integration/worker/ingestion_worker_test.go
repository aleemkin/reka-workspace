package worker_test

import (
	"encoding/json"
	"testing"

	learning "github.com/aleemkin/reka/internal/knowledge/learning"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestExtractionFailureAndMinorEditPreserveSchedule(t *testing.T) {
	f := testkit.NewLearning(t, testdb.Open(t)).BuildConcept()
	ctx := f.Context
	f.Schedule.State, f.Schedule.Stability, f.Schedule.Reps = "review", 12.5, 8
	testkit.RequireNoError(t, f.Store.Schedules().UpsertSchedule(ctx, &f.Schedule))

	queue := f.Store.NewJobQueue()
	feed := notes.NewService(f.Store, queue, model.NewULIDGen(), model.RealClock{}, nil)
	const content = "Mitochondria produce ATP efficiently through cellular respiration."
	revision := testkit.SyncNote(t, ctx, feed, f.Vault.ID, f.Note.Path, content)
	payload, _ := json.Marshal(extract.Job{NoteID: f.Note.ID, RevisionID: revision.RevisionID, VaultID: f.Vault.ID})
	provider := fakes.NewFakeProvider()
	worker := learning.NewExtractionWorker(f.Store, provider, queue, nil, nil)

	if err := worker.HandleExtractNote(ctx, payload); err == nil {
		t.Fatal("failed extraction was accepted")
	}
	version, err := f.Store.Concepts().GetLatestConceptVersion(ctx, f.Concept.ID)
	if err != nil || version == nil || version.Version != 1 {
		t.Fatalf("failed extraction changed concept history: %+v %v", version, err)
	}
	schedule, err := f.Store.Schedules().GetSchedule(ctx, f.Concept.ID)
	if err != nil || schedule == nil || *schedule != f.Schedule {
		t.Fatalf("failed extraction changed schedule: %+v %v", schedule, err)
	}

	provider.SetResponse("extract_note", []byte(`{"concepts":[{"key":"mitochondria","match_key":"mitochondria","title":"Mitochondria","statement":"`+content+`","kind":"mechanism","importance":"core"}]}`))
	testkit.RequireNoError(t, worker.HandleExtractNote(ctx, payload))
	version, err = f.Store.Concepts().GetLatestConceptVersion(ctx, f.Concept.ID)
	if err != nil || version == nil || version.Version != 2 || version.ChangeKind != "minor" || version.SourceRevisionID != revision.RevisionID {
		t.Fatalf("minor edit did not publish a revision: %+v %v", version, err)
	}
	schedule, err = f.Store.Schedules().GetSchedule(ctx, f.Concept.ID)
	if err != nil || schedule == nil || *schedule != f.Schedule {
		t.Fatalf("minor edit changed schedule: %+v %v", schedule, err)
	}
}
