package practice

import (
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/store"
)

// Workers generates questions and commits evaluations and schedules.
type Workers struct {
	store       *store.Store
	llmProvider llm.LLMProvider
	jobQueue    *jobs.JobQueue
	clock       model.Clock
	idGen       model.IDGen
}

func NewWorkers(st *store.Store, provider llm.LLMProvider, queue *jobs.JobQueue, clock model.Clock, ids model.IDGen) *Workers {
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
	runner.RegisterHandler("generate_questions", w.HandleGenerateQuestions)
}
