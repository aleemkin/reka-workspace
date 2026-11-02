package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	dbpkg "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/worker"
)

func TestWorkerService_HandleGenerateQuestions(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	vaultRepo := knowledge.NewVaultRepo(db)
	noteRepo := knowledge.NewNoteRepo(db)
	conceptRepo := cognitive.NewConceptRepo(db)
	questionRepo := curriculum.NewQuestionRepo(db)
	jobRepo := system.NewJobRepo(db)

	fakeLLM := llm.NewFakeProvider()
	questionGenJSON := `{
		"qtype": "explain",
		"question_text": "Explain how mitochondria power cellular functions.",
		"expected_answer": "Mitochondria generate ATP chemical energy through cellular respiration.",
		"rubric": [
			{"id": "r1", "text": "Mentions ATP generation", "weight": 2, "required": true, "concept_key": "mitochondria"},
			{"id": "r2", "text": "Mentions cellular respiration", "weight": 1, "required": false, "concept_key": "mitochondria"}
		],
		"est_answer_seconds": 30
	}`
	fakeLLM.SetResponse("generate_questions", []byte(questionGenJSON))

	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	queue := jobs.NewJobQueue(jobRepo)
	broadcaster := attempt.NewBroadcaster()
	locker := vault.NewLockManager()

	workerSvc := worker.NewService(worker.Config{
		QuestionRepo: questionRepo,
		ConceptRepo:  conceptRepo,
		NoteRepo:     noteRepo,
		VaultRepo:    vaultRepo,
		LLMProvider:  fakeLLM,
		ModelFast:    "fake-fast",
		Clock:        clock,
		IDGen:        idGen,
		Broadcaster:  broadcaster,
		JobQueue:     queue,
		VaultLock:    locker,
	})

	nowMS := clock.Now().UnixMilli()
	vaultID := "v_qgen"
	_ = vaultRepo.UpsertVaultWithUser(ctx, vaultID, "test-owner", "Vault", nowMS)

	noteID := "note_qgen"
	note := &knowledge.Note{
		ID:             noteID,
		VaultID:        vaultID,
		Path:           "Bio/Mito.md",
		Title:          "Mito",
		Lifecycle:      "active",
		Enrolled:       true,
		KnowledgeState: "unseen",
		Importance:     "core",
		LastSeenAt:     nowMS,
		UpdatedAt:      nowMS,
	}
	_ = noteRepo.UpsertNote(ctx, note)

	conceptID := "c_qgen"
	cvID := "cv_qgen"
	c := &cognitive.Concept{
		ID:               conceptID,
		NoteID:           noteID,
		Key:              "mitochondria",
		Status:           "active",
		CurrentVersionID: cvID,
		Position:         0,
		CreatedAt:        nowMS,
		UpdatedAt:        nowMS,
	}
	_ = conceptRepo.InsertConcept(ctx, c)
	cv := &cognitive.ConceptVersion{
		ID:               cvID,
		ConceptID:        conceptID,
		Version:          1,
		Title:            "Mitochondria",
		Statement:        "Mitochondria generate ATP chemical energy through cellular respiration.",
		Kind:             "mechanism",
		Importance:       "core",
		KeyTerms:         `[{"term":"ATP"}]`,
		Anchors:          `[]`,
		ChangeKind:       "initial",
		SourceRevisionID: "rev_1",
		CreatedAt:        nowMS,
	}
	_ = conceptRepo.InsertConceptVersion(ctx, cv)

	runner := jobs.NewRunner(queue)
	workerSvc.Register(runner)

	payload := map[string]string{"concept_id": conceptID}
	if err := queue.Enqueue(ctx, "generate_questions", 1, payload, "gen:"+conceptID, 0); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()
	runner.Start(runCtx)
	defer runner.Stop(ctx)

	// Poll until question version is created in DB
	deadline := time.Now().Add(3 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		var count int
		_ = db.Reader().QueryRow("SELECT COUNT(*) FROM question_versions").Scan(&count)
		if count >= 1 {
			found = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if !found {
		t.Fatal("timed out waiting for generate_questions job to persist question version")
	}

	var qType string
	if err := db.Writer().QueryRow(dbpkg.Rebind("SELECT qtype FROM questions WHERE primary_concept_id = $1"), conceptID).Scan(&qType); err != nil {
		t.Fatalf("failed to query question: %v", err)
	}
	if qType != "explain" {
		t.Errorf("expected qtype 'explain', got %q", qType)
	}

	// Test direct common GenerateQuestionForConcept with a scenario angle
	scenarioJSON := `{
		"qtype": "troubleshoot",
		"question_text": "A server reports high cellular respiration latency under load. What do you check?",
		"expected_answer": "Check mitochondrial ATP synthase output and respiratory chain saturation.",
		"rubric": [
			{"id": "r1", "text": "Identifies ATP synthase saturation", "weight": 2, "required": true, "concept_key": "mitochondria"},
			{"id": "r2", "text": "Proposes checking respiratory chain", "weight": 1, "required": false, "concept_key": "mitochondria"}
		],
		"est_answer_seconds": 35
	}`
	fakeLLM.SetResponse("generate_questions", []byte(scenarioJSON))

	q, qv, err := workerSvc.QuestionWorker().GenerateQuestionForConcept(ctx, conceptID, "troubleshoot")
	if err != nil {
		t.Fatalf("GenerateQuestionForConcept: %v", err)
	}
	if q.QType != "scenario" {
		t.Errorf("expected qtype 'scenario' for troubleshoot angle, got %q", q.QType)
	}
	if qv.QuestionText != "A server reports high cellular respiration latency under load. What do you check?" {
		t.Errorf("unexpected question_text: %s", qv.QuestionText)
	}
}
