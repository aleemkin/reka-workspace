package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
	"github.com/aleemkin/reka/internal/core/worker"
)

func TestWorkerService_HandleEvaluateAttempt(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()

	fixture := testkit.NewLearning(t, db)
	fixture.BuildAttempt()
	repositories := fixture.Store
	conceptRepo, attemptRepo := repositories.Concepts(), repositories.Attempts()
	evalRepo := repositories.Evaluations()
	reviewLogRepo := repositories.ReviewLogs()

	fakeLLM := fakes.NewFakeProvider()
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
	queue := jobs.NewJobQueue(repositories.Jobs())

	workerSvc := worker.NewService(worker.Config{
		Store: repositories, LLMProvider: fakeLLM,
		Clock: clock, IDGen: idGen, JobQueue: queue,
	})
	attemptRec := &fixture.Attempt
	conceptID := fixture.Concept.ID
	runner := jobs.NewRunner(queue)
	workerSvc.Register(runner)

	// Enqueue evaluate_attempt job
	payload := map[string]string{"attempt_id": attemptRec.ID}
	if err := queue.EnqueueTx(ctx, queue.Repo, "evaluate_attempt", 0, payload, "eval:"+attemptRec.ID, 0); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	queue.Notify()

	// Start runner
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()
	runner.Start(runCtx)
	defer runner.Stop(ctx)

	// Wait for the evaluation to commit.
	deadline := time.Now().Add(3 * time.Second)
	for {
		current, err := attemptRepo.GetAttemptByID(ctx, attemptRec.ID)
		if err == nil && current != nil && current.PipelineState == string(model.PipeEvaluated) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for attempt evaluation")
		}
		time.Sleep(20 * time.Millisecond)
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
