package app

import (
	"github.com/aleemkin/reka/internal/core/ai"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/notes"
	"github.com/aleemkin/reka/internal/core/practice"
	"github.com/aleemkin/reka/internal/core/store"
)

func (application *App) configureWorker(cfg Config, persistence *store.Store, clock model.Clock, idGen model.IDGen) {
	runner := jobs.NewRunner(application.jobQueue)
	runner.AudioLimit = cfg.AudioConcurrency
	runner.Fair = true
	runner.Pools[0], runner.Pools[1], runner.Pools[2] = cfg.WorkerInteractive, cfg.WorkerBackground, cfg.WorkerMaintenance
	var llmProvider llm.LLMProvider = cfg.LLMProvider
	if llmProvider == nil {
		llmProvider = ai.Learning{Service: application.aiService}
	}
	notes.NewExtractionWorker(persistence, llmProvider, application.jobQueue, clock, idGen).Register(runner)
	practice.NewWorkers(persistence, llmProvider, application.jobQueue, clock, idGen).Register(runner)
	application.runner = runner
}
