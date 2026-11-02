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
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/worker"
)

func TestWorkerService_HandleEvaluateAttempt(t *testing.T) {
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
	judgeJSON := `{
		"points": [
			{"id": "r1", "verdict": "hit", "evidence": "ATP", "note": "mentioned"},
			{"id": "r2", "verdict": "hit", "evidence": "cellular respiration", "note": "mentioned"}
		],
		"contradictions": [],
		"judge_confidence": 0.95,
		"feedback_spoken": "Great job explaining ATP production and respiration.",
		"no_answer": false
	}`
	fakeLLM.SetResponse("evaluate_attempt", []byte(judgeJSON))

	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	broadcaster := attempt.NewBroadcaster()
	locker := vault.NewLockManager()
	queue := jobs.NewJobQueue(jobRepo)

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
		ModelFast:      "fake-fast",
		Clock:          clock,
		IDGen:          idGen,
		Broadcaster:    broadcaster,
		JobQueue:       queue,
		VaultLock:      locker,
	})

	runner := jobs.NewRunner(queue)
	workerSvc.Register(runner)

	// Seed Vault & Settings
	nowMS := clock.Now().UnixMilli()
	vaultID := "v_1"
	if err := vaultRepo.UpsertVaultWithUser(ctx, vaultID, "test-owner", "Biology Vault", nowMS); err != nil {
		t.Fatalf("UpsertVault: %v", err)
	}
	settings := &knowledge.VaultSettings{
		VaultID:             vaultID,
		DesiredRetention:    0.9,
		NewConceptsPerDay:   0,
		NewEveryNReviews:    0,
		ConceptCooldownMin:  0,
		RelearnDelayMin:     10,
		MaxIntervalDays:     365,
		AllowPracticeAhead:  true,
		DayStartHour:        4,
		Timezone:            "UTC",
		Language:            "en",
		DefaultFeedbackMode: "deferred",
		FsrsVersion:         "fsrs6",
		FsrsParams:          "",
		Extra:               "{}",
	}
	if err := vaultRepo.UpdateSettings(ctx, settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	// Seed Note
	noteID := "note_1"
	note := &knowledge.Note{
		ID:             noteID,
		VaultID:        vaultID,
		Path:           "Bio/Cell.md",
		Title:          "Cell Biology",
		Lifecycle:      "active",
		Enrolled:       true,
		KnowledgeState: "unseen",
		Importance:     "core",
		LastSeenAt:     nowMS,
		UpdatedAt:      nowMS,
	}
	if err := noteRepo.UpsertNote(ctx, note); err != nil {
		t.Fatalf("UpsertNote: %v", err)
	}

	// Seed Concept & Version
	conceptID := "c_1"
	cvID := "cv_1"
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
	if err := conceptRepo.InsertConcept(ctx, c); err != nil {
		t.Fatalf("InsertConcept: %v", err)
	}
	cv := &cognitive.ConceptVersion{
		ID:               cvID,
		ConceptID:        conceptID,
		Version:          1,
		Title:            "Mitochondria Function",
		Statement:        "Mitochondria produce ATP through cellular respiration.",
		Kind:             "mechanism",
		Importance:       "core",
		KeyTerms:         `[{"term":"ATP"}]`,
		Anchors:          `[]`,
		ChangeKind:       "initial",
		SourceRevisionID: "rev_1",
		CreatedAt:        nowMS,
	}
	if err := conceptRepo.InsertConceptVersion(ctx, cv); err != nil {
		t.Fatalf("InsertConceptVersion: %v", err)
	}

	// Seed Question & QuestionVersion
	qID := "q_1"
	qvID := "qv_1"
	q := &curriculum.Question{
		ID:               qID,
		VaultID:          vaultID,
		PrimaryConceptID: conceptID,
		QType:            "explain",
		Status:           "active",
		CreatedAt:        nowMS,
	}
	if err := questionRepo.InsertQuestion(ctx, q); err != nil {
		t.Fatalf("InsertQuestion: %v", err)
	}
	rubricJSON := `[
		{"id":"r1","text":"ATP production","weight":2,"required":true,"concept_key":"mitochondria"},
		{"id":"r2","text":"Cellular respiration","weight":1,"required":false,"concept_key":"mitochondria"}
	]`
	qv := &curriculum.QuestionVersion{
		ID:                qvID,
		QuestionID:        qID,
		Version:           1,
		QuestionText:      "How do mitochondria produce energy?",
		ExpectedAnswer:    "Mitochondria produce ATP through cellular respiration.",
		Rubric:            rubricJSON,
		ConceptVersionIDs: `["` + cvID + `"]`,
		CreatedAt:         nowMS,
	}
	if err := questionRepo.InsertQuestionVersion(ctx, qv); err != nil {
		t.Fatalf("InsertQuestionVersion: %v", err)
	}

	// Seed Attempt
	transcript := "Mitochondria produce ATP through cellular respiration."
	speechMeta := `{"speech_ms": 2500}`
	attemptRec := &practice.Attempt{
		ID:                "att_1",
		VaultID:           vaultID,
		ConceptID:         conceptID,
		NoteID:            noteID,
		QuestionVersionID: qvID,
		InputMode:         "voice",
		FeedbackMode:      "deferred",
		PipelineState:     "transcribed",
		Transcript:        &transcript,
		SpeechMeta:        &speechMeta,
		CreatedAt:         nowMS,
	}
	if err := attemptRepo.InsertAttempt(ctx, attemptRec); err != nil {
		t.Fatalf("InsertAttempt: %v", err)
	}

	// Subscribe to pub-sub before starting runner
	ch, unsubscribe := broadcaster.Subscribe(attemptRec.ID)
	defer unsubscribe()

	// Enqueue evaluate_attempt job
	payload := map[string]string{"attempt_id": attemptRec.ID}
	if err := queue.Enqueue(ctx, "evaluate_attempt", 0, payload, "eval:"+attemptRec.ID, 0); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Start runner
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()
	runner.Start(runCtx)
	defer runner.Stop(ctx)

	// Await broadcast or timeout
	select {
	case <-ch:
		// Broadcast received!
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for attempt evaluation broadcast")
	}

	// Verify updated attempt state
	updatedAttempt, err := attemptRepo.GetAttemptByID(ctx, attemptRec.ID)
	if err != nil || updatedAttempt == nil {
		t.Fatalf("GetAttemptByID: %v", err)
	}
	if updatedAttempt.PipelineState != string(model.PipeEvaluated) {
		t.Errorf("pipeline_state = %q, want %q", updatedAttempt.PipelineState, model.PipeEvaluated)
	}

	// Verify Evaluation record
	eval, err := evalRepo.GetCurrentEvaluationByAttemptID(ctx, attemptRec.ID)
	if err != nil || eval == nil {
		t.Fatalf("GetEvaluationByAttemptID: %v", err)
	}
	if eval.Overall != "correct" {
		t.Errorf("evaluation overall = %q, want correct", eval.Overall)
	}

	// Verify ReviewLog
	reviewLog, err := reviewLogRepo.GetActiveReviewLogByAttemptID(ctx, attemptRec.ID)
	if err != nil || reviewLog == nil {
		t.Fatalf("GetActiveReviewLogByAttemptID: %v", err)
	}
	if reviewLog.Rating < 1 || reviewLog.Rating > 4 {
		t.Errorf("reviewLog rating = %d, want in [1, 4]", reviewLog.Rating)
	}

	// Verify ConceptSchedule
	sched, err := conceptRepo.GetSchedule(ctx, conceptID)
	if err != nil || sched == nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if sched.Stability <= 0 {
		t.Errorf("stability = %f, want > 0", sched.Stability)
	}
	if sched.Reps != 1 {
		t.Errorf("reps = %d, want 1", sched.Reps)
	}
}
