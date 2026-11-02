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
	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/worker"
)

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

			noteID := "note_fp"
			note := &knowledge.Note{
				ID:             noteID,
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
			if err := noteRepo.UpsertNote(ctx, note); err != nil {
				t.Fatalf("UpsertNote: %v", err)
			}

			conceptID := "concept_fp"
			cvID := "cv_fp"
			c := &cognitive.Concept{
				ID:               conceptID,
				NoteID:           noteID,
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
				QuestionText:      "How do mitochondria produce energy?",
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
				NoteID:            noteID,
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
