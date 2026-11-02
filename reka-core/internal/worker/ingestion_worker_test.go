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
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/worker"
)

func TestWorkerService_HandleExtractNote(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	vaultRepo := knowledge.NewVaultRepo(db)
	noteRepo := knowledge.NewNoteRepo(db)
	conceptRepo := cognitive.NewConceptRepo(db)
	questionRepo := curriculum.NewQuestionRepo(db)
	practiceRepo := practice.NewPracticeRepo(db)
	attemptRepo := practice.NewAttemptRepo(db)
	evalRepo := practice.NewEvaluationRepo(db)
	reviewLogRepo := practice.NewReviewLogRepo(db)
	jobRepo := system.NewJobRepo(db)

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
	queue := jobs.NewJobQueue(jobRepo)
	broadcaster := attempt.NewBroadcaster()
	locker := vault.NewLockManager()

	workerSvc := worker.NewService(worker.Config{
		AttemptRepo:    attemptRepo,
		PracticeRepo:   practiceRepo,
		QuestionRepo:   questionRepo,
		ConceptRepo:    conceptRepo,
		NoteRepo:       noteRepo,
		EvaluationRepo: evalRepo,
		ReviewLogRepo:  reviewLogRepo,
		VaultRepo:      vaultRepo,
		LLMProvider:    fakeLLM,
		ModelFast:      "model-fast",
		Clock:          clock,
		IDGen:          idGen,
		Broadcaster:    broadcaster,
		JobQueue:       queue,
		VaultLock:      locker,
	})

	nowMS := clock.Now().UnixMilli()
	if err := vaultRepo.UpsertVaultWithUser(ctx, "vault_1", "test-owner", "Bio Vault", nowMS); err != nil {
		t.Fatalf("UpsertVault: %v", err)
	}
	if err := noteRepo.UpsertNote(ctx, &knowledge.Note{
		ID:             "note_1",
		VaultID:        "vault_1",
		Path:           "Bio/Cells.md",
		Title:          "Cells",
		Lifecycle:      "active",
		Enrolled:       true,
		KnowledgeState: "unseen",
		Importance:     "supporting",
		LastSeenAt:     nowMS,
		UpdatedAt:      nowMS,
	}); err != nil {
		t.Fatalf("UpsertNote: %v", err)
	}
	if err := noteRepo.InsertRevision(ctx, &knowledge.NoteRevision{
		ID:              "rev_1",
		NoteID:          "note_1",
		RawHash:         "hash_1",
		SemanticHash:    "sem_hash_1",
		Minhash:         []byte{1, 2, 3, 4},
		Sections:        "[]",
		Content:         []byte("# Cells\n\n## Energy\n\nMitochondria generate ATP chemical energy"),
		WordCount:       8,
		ClientMtime:     nowMS,
		ObservedAt:      nowMS,
		ExtractionState: "pending",
	}); err != nil {
		t.Fatalf("InsertRevision: %v", err)
	}
	if err := noteRepo.UpdateNoteCurrentRevision(ctx, "note_1", "rev_1", nowMS); err != nil {
		t.Fatalf("UpdateNoteCurrentRevision: %v", err)
	}

	payload, _ := json.Marshal(map[string]string{
		"note_id":     "note_1",
		"revision_id": "rev_1",
		"vault_id":    "vault_1",
	})

	if err := workerSvc.HandleExtractNote(ctx, payload); err != nil {
		t.Fatalf("HandleExtractNote: %v", err)
	}

	concepts, err := conceptRepo.GetConceptsByNoteID(ctx, "note_1")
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
