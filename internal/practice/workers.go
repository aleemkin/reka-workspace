package practice

import (
	"context"

	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/practice/grading/judge"
)

type AttemptJudge interface {
	JudgeAttempt(context.Context, judge.Input) (*judge.Response, error)
}

type Workers struct {
	store       *store.Store
	llmProvider AttemptJudge
	jobQueue    *jobs.JobQueue
	clock       model.Clock
	idGen       model.IDGen
}

func NewWorkers(st *store.Store, provider AttemptJudge, queue *jobs.JobQueue, clock model.Clock, ids model.IDGen) *Workers {
	if clock == nil {
		clock = model.RealClock{}
	}
	if ids == nil {
		ids = model.NewULIDGen()
	}
	return &Workers{store: st, llmProvider: provider, jobQueue: queue, clock: clock, idGen: ids}
}

func (w *Workers) Register(runner *jobs.Runner) {
	runner.RegisterHandler("evaluate_attempt", w.HandleEvaluateAttempt)
}
