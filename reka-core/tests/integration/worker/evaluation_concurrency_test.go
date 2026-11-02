package worker_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
	"github.com/aleemkin/reka-core/internal/testkit/fakes"
	"github.com/aleemkin/reka-core/internal/worker"
)

func TestIndependentEvaluationWorkers(t *testing.T) {
	for _, sameAttempt := range []bool{true, false} {
		name := "simultaneous_reviews"
		if sameAttempt {
			name = "duplicate_delivery"
		}
		t.Run(name, func(t *testing.T) {
			db := testdb.Open(t)
			ctx := context.Background()

			fixture := testkit.NewLearning(t, db)
			fixture.BuildAttempt()
			repositories := fixture.Store
			conceptRepo, attemptRepo := repositories.Concepts(), repositories.Attempts()
			evalRepo := repositories.Evaluations()

			fakeLLM := fakes.NewFakeProvider()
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
			queue := jobs.NewJobQueue(repositories.Jobs())

			workerSvc := worker.NewService(worker.Config{
				Store: repositories, LLMProvider: fakeLLM, ModelFast: "fake-fast",
				Clock: clock, IDGen: idGen, Broadcaster: broadcaster, JobQueue: queue, VaultLock: locker,
			})
			attemptRec := &fixture.Attempt
			conceptID := fixture.Concept.ID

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
