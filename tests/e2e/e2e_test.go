package e2e_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	learning "github.com/aleemkin/reka/internal/knowledge/learning"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/speech"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestSpokenPracticeAcrossServices(t *testing.T) {
	f := testkit.NewLearning(t, testdb.Open(t)).BuildNote()
	ctx, cancel := context.WithTimeout(f.Context, 20*time.Second)
	defer cancel()

	queue := f.Store.NewJobQueue()
	provider := fakes.NewPracticeProvider()
	objects := &fakes.Recordings{}
	learningRunner := jobs.NewRunner(queue)
	learningRunner.Pools = [3]int{1, 1, 0}
	learning.NewExtractionWorker(f.Store, provider, queue, nil, nil).Register(learningRunner)
	learning.NewQuestionWorker(f.Store, provider, nil, nil).Register(learningRunner)
	practice.NewWorkers(f.Store, provider, queue, nil, nil).Register(learningRunner)
	transcriber := &fakes.FakeASREngine{FixedTranscript: fakes.MockTranscript("Mitochondria produce ATP through cellular respiration.")}
	speechRunner := jobs.NewRunner(queue)
	speechRunner.Pools = [3]int{0, 0, 1}
	practice.RegisterTranscription(speechRunner, f.Store, queue, objects, speech.NewService(transcriber), model.RealClock{})
	start := func(runner *jobs.Runner) {
		t.Helper()
		runner.Start(ctx)
		t.Cleanup(func() { runner.Stop(context.Background()) })
		testkit.RequireNoError(t, runner.StartError())
	}
	start(learningRunner)

	payload := extract.Job{NoteID: f.Note.ID, RevisionID: f.Revision.ID, VaultID: f.Vault.ID}
	testkit.RequireNoError(t, queue.EnqueueTx(ctx, queue.Repo, "extract_note", 1, payload, "extract:"+f.Revision.ID, 0))
	service := practice.NewService(f.Store)
	var next *practice.NextPracticeItemResponse
	for ctx.Err() == nil {
		item, err := service.GetNextItem(ctx, f.Vault.ID)
		testkit.RequireNoError(t, err)
		if !item.Done {
			next = item
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if next == nil || next.AttemptID == "" {
		t.Fatal("extraction and generation did not produce a practice item")
	}

	submissions := practice.NewSubmissions(f.Store, objects, queue, nil, nil)
	wav := fakes.ToneWAV()
	grant, err := submissions.AuthorizeUpload(ctx, next.AttemptID, int64(len(wav)), fmt.Sprintf("%x", sha256.Sum256(wav)))
	testkit.RequireNoError(t, err)
	if !objects.Put(grant.Key, wav) {
		t.Fatal("could not store fixture recording")
	}
	for range 2 {
		if accepted, err := submissions.ConfirmUpload(ctx, next.AttemptID, grant.Key); err != nil || accepted.PipelineState != "received" {
			t.Fatalf("confirmation: %+v %v", accepted, err)
		}
	}
	start(speechRunner)
	status, err := submissions.GetStatus(ctx, next.AttemptID, 10*time.Second)
	if err != nil || status.Status != "completed" || status.Overall != "correct" || status.Transcript == "" {
		t.Fatalf("spoken practice: %+v %v", status, err)
	}
	schedule, err := f.Store.Schedules().GetSchedule(ctx, next.ConceptID)
	if err != nil || schedule.Reps != 1 || schedule.Stability <= 0 {
		t.Fatalf("expected one scheduled review: %+v %v", schedule, err)
	}
}
