// Package worker_test tests the decoupled background workers.
package worker_test

import (
	"context"
	"encoding/json"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	dbpkg "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/worker"
)

func setupTestDB(t *testing.T) dbpkg.Database {
	t.Helper()
	database := testdb.Open(t)
	if err := storeAuth.NewAuthRepo(database).CreateUser(context.Background(), &storeAuth.User{ID: "test-owner", GoogleID: "worker-test-sub", Email: "worker@example.test", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestWorkerService_HandleExtractCard(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	vaultRepo := knowledge.NewVaultRepo(db)
	cardRepo := knowledge.NewCardRepo(db)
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
	fakeLLM.SetResponse("extract_card", []byte(extractJSON))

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
		CardRepo:       cardRepo,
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
	if err := cardRepo.UpsertCard(ctx, &knowledge.Card{
		ID:             "card_1",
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
		t.Fatalf("UpsertCard: %v", err)
	}
	if err := cardRepo.InsertRevision(ctx, &knowledge.CardRevision{
		ID:              "rev_1",
		CardID:          "card_1",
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
	if err := cardRepo.UpdateCardCurrentRevision(ctx, "card_1", "rev_1", nowMS); err != nil {
		t.Fatalf("UpdateCardCurrentRevision: %v", err)
	}

	payload, _ := json.Marshal(map[string]string{
		"card_id":     "card_1",
		"revision_id": "rev_1",
		"vault_id":    "vault_1",
	})

	if err := workerSvc.HandleExtractCard(ctx, payload); err != nil {
		t.Fatalf("HandleExtractCard: %v", err)
	}

	concepts, err := conceptRepo.GetConceptsByCardID(ctx, "card_1")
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

func TestWorkerService_HandleGenerateQuestions(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	vaultRepo := knowledge.NewVaultRepo(db)
	cardRepo := knowledge.NewCardRepo(db)
	conceptRepo := cognitive.NewConceptRepo(db)
	questionRepo := curriculum.NewQuestionRepo(db)
	jobRepo := system.NewJobRepo(db)

	fakeLLM := llm.NewFakeProvider()
	questionGenJSON := `{
		"qtype": "explain",
		"prompt_text": "Explain how mitochondria power cellular functions.",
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
		CardRepo:     cardRepo,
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

	cardID := "card_qgen"
	card := &knowledge.Card{
		ID:             cardID,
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
	_ = cardRepo.UpsertCard(ctx, card)

	conceptID := "c_qgen"
	cvID := "cv_qgen"
	c := &cognitive.Concept{
		ID:               conceptID,
		CardID:           cardID,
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
		"prompt_text": "A server reports high cellular respiration latency under load. What do you check?",
		"expected_answer": "Check mitochondrial ATP synthase output and respiratory chain saturation.",
		"rubric": [
			{"id": "r1", "text": "Identifies ATP synthase saturation", "weight": 2, "required": true, "concept_key": "mitochondria"},
			{"id": "r2", "text": "Proposes checking respiratory chain", "weight": 1, "required": false, "concept_key": "mitochondria"}
		],
		"est_answer_seconds": 35
	}`
	fakeLLM.SetResponse("generate_questions", []byte(scenarioJSON))

	q, qv, err := workerSvc.PromptWorker().GenerateQuestionForConcept(ctx, conceptID, "troubleshoot")
	if err != nil {
		t.Fatalf("GenerateQuestionForConcept: %v", err)
	}
	if q.QType != "scenario" {
		t.Errorf("expected qtype 'scenario' for troubleshoot angle, got %q", q.QType)
	}
	if qv.PromptText != "A server reports high cellular respiration latency under load. What do you check?" {
		t.Errorf("unexpected prompt_text: %s", qv.PromptText)
	}
}

func TestWorkerService_HandleEvaluateAttempt(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	vaultRepo := knowledge.NewVaultRepo(db)
	cardRepo := knowledge.NewCardRepo(db)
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
		CardRepo:       cardRepo,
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

	// Seed Card
	cardID := "card_1"
	card := &knowledge.Card{
		ID:             cardID,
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
	if err := cardRepo.UpsertCard(ctx, card); err != nil {
		t.Fatalf("UpsertCard: %v", err)
	}

	// Seed Concept & Version
	conceptID := "c_1"
	cvID := "cv_1"
	c := &cognitive.Concept{
		ID:               conceptID,
		CardID:           cardID,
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
		PromptText:        "How do mitochondria produce energy?",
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
		CardID:            cardID,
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

func TestIndependentEvaluationWorkers(t *testing.T) {
	for _, sameAttempt := range []bool{true, false} {
		name := "simultaneous_reviews"
		if sameAttempt {
			name = "duplicate_delivery"
		}
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			ctx := context.Background()

			vaultRepo := knowledge.NewVaultRepo(db)
			cardRepo := knowledge.NewCardRepo(db)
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
			{"id": "r2", "verdict": "hit", "evidence": "respiration", "note": "mentioned"}
		],
		"contradictions": [],
		"judge_confidence": 0.98,
		"feedback_spoken": "Spot on response.",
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
				CardRepo:       cardRepo,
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

			nowMS := clock.Now().UnixMilli()
			vaultID := "v_fp"
			if err := vaultRepo.UpsertVaultWithUser(ctx, vaultID, "test-owner", "FastPath Vault", nowMS); err != nil {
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
				DefaultFeedbackMode: "immediate",
				FsrsVersion:         "fsrs6",
				FsrsParams:          "",
				Extra:               "{}",
			}
			if err := vaultRepo.UpdateSettings(ctx, settings); err != nil {
				t.Fatalf("UpdateSettings: %v", err)
			}

			cardID := "card_fp"
			card := &knowledge.Card{
				ID:             cardID,
				VaultID:        vaultID,
				Path:           "Bio/FP.md",
				Title:          "FP Biology",
				Lifecycle:      "active",
				Enrolled:       true,
				KnowledgeState: "unseen",
				Importance:     "core",
				LastSeenAt:     nowMS,
				UpdatedAt:      nowMS,
			}
			if err := cardRepo.UpsertCard(ctx, card); err != nil {
				t.Fatalf("UpsertCard: %v", err)
			}

			conceptID := "concept_fp"
			cvID := "cv_fp"
			c := &cognitive.Concept{
				ID:               conceptID,
				CardID:           cardID,
				Key:              "mitochondria_fp",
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

			qID := "q_fp"
			qvID := "qv_fp"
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
		{"id":"r1","text":"ATP production","weight":2,"required":true,"concept_key":"mitochondria_fp"},
		{"id":"r2","text":"Cellular respiration","weight":1,"required":false,"concept_key":"mitochondria_fp"}
	]`
			qv := &curriculum.QuestionVersion{
				ID:                qvID,
				QuestionID:        qID,
				Version:           1,
				PromptText:        "How do mitochondria produce energy?",
				ExpectedAnswer:    "Mitochondria produce ATP through cellular respiration.",
				Rubric:            rubricJSON,
				ConceptVersionIDs: `["` + cvID + `"]`,
				CreatedAt:         nowMS,
			}
			if err := questionRepo.InsertQuestionVersion(ctx, qv); err != nil {
				t.Fatalf("InsertQuestionVersion: %v", err)
			}

			transcript := "Mitochondria produce ATP through cellular respiration."
			speechMeta := `{"speech_ms": 2500}`
			attemptRec := &practice.Attempt{
				ID:                "att_fp",
				VaultID:           vaultID,
				ConceptID:         conceptID,
				CardID:            cardID,
				QuestionVersionID: qvID,
				InputMode:         "voice",
				FeedbackMode:      "immediate",
				PipelineState:     "transcribed",
				Transcript:        &transcript,
				SpeechMeta:        &speechMeta,
				CreatedAt:         nowMS,
			}
			if err := attemptRepo.InsertAttempt(ctx, attemptRec); err != nil {
				t.Fatalf("InsertAttempt: %v", err)
			}

			// Subscribe to broadcast
			ch, unsub := broadcaster.Subscribe(attemptRec.ID)
			defer unsub()

			// Independent services own independent pools and LockManagers.
			second := worker.NewService(worker.Config{Store: store.New(testdb.Peer(t, db)), LLMProvider: fakeLLM, ModelFast: "fake-fast", Clock: clock, IDGen: model.NewULIDGen(), JobQueue: queue, VaultLock: vault.NewLockManager()})
			secondAttemptID := attemptRec.ID
			expectedReps := 1
			if !sameAttempt {
				other := *attemptRec
				other.ID = "att_other"
				if err := attemptRepo.InsertAttempt(ctx, &other); err != nil {
					t.Fatal(err)
				}
				secondAttemptID = other.ID
				expectedReps = 2
			}
			payload, _ := json.Marshal(map[string]string{"attempt_id": attemptRec.ID})
			secondPayload, _ := json.Marshal(map[string]string{"attempt_id": secondAttemptID})
			errs := make(chan error, 2)
			go func() { errs <- workerSvc.HandleEvaluateAttempt(ctx, payload) }()
			go func() { errs <- second.HandleEvaluateAttempt(ctx, secondPayload) }()
			for range 2 {
				if err := <-errs; err != nil {
					t.Fatal(err)
				}
			}
			schedule, err := conceptRepo.GetSchedule(ctx, conceptID)
			if err != nil || schedule == nil || schedule.Reps != expectedReps {
				t.Fatalf("unexpected schedule advancement: %+v %v", schedule, err)
			}

			// Verify broadcast occurred immediately
			select {
			case <-ch:
				// Broadcast successfully sent to long-poller!
			default:
				t.Fatal("expected broadcast after committed evaluation")
			}

			// Verify attempt transitioned to evaluated
			updated, err := attemptRepo.GetAttemptByID(ctx, attemptRec.ID)
			if err != nil || updated == nil {
				t.Fatalf("GetAttemptByID failed: %v", err)
			}
			if updated.PipelineState != string(model.PipeEvaluated) {
				t.Errorf("pipeline_state = %q, want %q", updated.PipelineState, model.PipeEvaluated)
			}

			// Verify evaluation record exists
			eval, err := evalRepo.GetCurrentEvaluationByAttemptID(ctx, attemptRec.ID)
			if err != nil || eval == nil {
				t.Fatalf("GetEvaluationByAttemptID failed: %v", err)
			}
			if eval.Overall != "correct" {
				t.Errorf("overall = %q, want correct", eval.Overall)
			}
		})
	}
}
