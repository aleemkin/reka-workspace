package worker_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
	"github.com/aleemkin/reka-core/internal/worker"
)

func TestWorkerService_HandleExtractNote(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()

	fixture := testkit.NewLearning(t, db)
	fixture.Note.Importance = "supporting"
	fixture.BuildNote()
	repositories := fixture.Store
	conceptRepo := repositories.Concepts()
	fakeLLM := llm.NewFakeProvider()
	extractJSON := `{
		"concepts": [
			{
				"key": "mitochondria-energy",
				"title": "Mitochondria Energy Production",
				"statement": "Mitochondria generate ATP chemical energy through cellular respiration.",
				"kind": "mechanism",
				"importance": "core",
				"key_terms": [{"term": "ATP", "importance": "primary"}],
				"anchors": [{"heading": "Energy", "quote": "Mitochondria generate ATP chemical energy"}]
			}
		]
	}`
	fakeLLM.SetResponse("extract_note", []byte(extractJSON))

	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	queue := jobs.NewJobQueue(repositories.Jobs())
	broadcaster := attempt.NewBroadcaster()
	locker := vault.NewLockManager()

	workerSvc := worker.NewService(worker.Config{Store: repositories, LLMProvider: fakeLLM, ModelFast: "model-fast", Clock: clock, IDGen: idGen, JobQueue: queue, VaultLock: locker, Broadcaster: broadcaster})

	payload, _ := json.Marshal(map[string]string{
		"note_id":     fixture.Note.ID,
		"revision_id": fixture.Revision.ID,
		"vault_id":    fixture.Vault.ID,
	})

	if err := workerSvc.HandleExtractNote(ctx, payload); err != nil {
		t.Fatalf("HandleExtractNote: %v", err)
	}

	concepts, err := conceptRepo.GetConceptsByNoteID(ctx, fixture.Note.ID)
	if err != nil || len(concepts) != 1 {
		t.Fatalf("expected 1 concept, got %d (err: %v)", len(concepts), err)
	}

	if concepts[0].Concept.Key != "mitochondria-energy" {
		t.Errorf("expected key mitochondria-energy, got %s", concepts[0].Concept.Key)
	}

	// Verify generate_questions job was enqueued
	var jobCount int
	err = db.Reader().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind = 'generate_questions'").Scan(&jobCount)
	if err != nil || jobCount != 1 {
		t.Fatalf("expected 1 generate_questions job, got %d (err: %v)", jobCount, err)
	}
}
