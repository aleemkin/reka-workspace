package worker_test

import (
	"encoding/json"
	"testing"

	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestIndependentEvaluationWorkers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reviews int
	}{{"duplicate delivery", 1}, {"simultaneous reviews", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			db := testdb.Open(t)
			ctx := t.Context()
			fixture := testkit.NewLearning(t, db).BuildAttempt()
			repositories := fixture.Store
			attemptRepo := repositories.Attempts()
			evalRepo := repositories.Evaluations()

			fakeLLM := fakes.NewPracticeProvider()
			queue := repositories.NewJobQueue()

			workerSvc := practice.NewWorkers(repositories, fakeLLM, queue, nil, nil)
			attemptRec := &fixture.Attempt
			conceptID := fixture.Concept.ID

			second := practice.NewWorkers(store.New(testdb.Peer(t, db)), fakeLLM, queue, nil, nil)
			secondAttemptID := attemptRec.ID
			if tc.reviews == 2 {
				other := *attemptRec
				other.ID = "att_other"
				testkit.RequireNoError(t, attemptRepo.InsertAttempt(ctx, &other))
				secondAttemptID = other.ID
			}
			payload, _ := json.Marshal(map[string]string{"attempt_id": attemptRec.ID})
			secondPayload, _ := json.Marshal(map[string]string{"attempt_id": secondAttemptID})
			errs := make(chan error, 2)
			go func() { errs <- workerSvc.HandleEvaluateAttempt(ctx, payload) }()
			go func() { errs <- second.HandleEvaluateAttempt(ctx, secondPayload) }()
			for range 2 {
				testkit.RequireNoError(t, <-errs)
			}
			schedule, err := repositories.Schedules().GetSchedule(ctx, conceptID)
			if err != nil || schedule == nil || schedule.Reps != tc.reviews {
				t.Fatalf("unexpected schedule advancement: %+v %v", schedule, err)
			}

			eval, err := evalRepo.GetCurrentEvaluationByAttemptID(ctx, attemptRec.ID)
			if err != nil || eval == nil || eval.Overall != "correct" {
				t.Fatalf("unexpected evaluation: %+v %v", eval, err)
			}
		})
	}
}
