package app

import (
	"context"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/ai/tutor"
	"github.com/aleemkin/reka/internal/app/client"
	"github.com/aleemkin/reka/internal/knowledge/learning"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/practice"
)

type LearningTasks interface {
	learning.Extractor
	learning.QuestionGenerator
	practice.AttemptJudge
}

func (application *App) configureWorker(cfg Config, persistence *store.Store, clock model.Clock, idGen model.IDGen) error {
	aiService, err := ai.New(application.db, cfg.ChatGPTCredentialKey)
	if err != nil {
		return err
	}
	queue := persistence.NewJobQueue()
	runner := jobs.NewRunner(queue)
	runner.Pools[0], runner.Pools[1] = cfg.WorkerInteractive, cfg.WorkerBackground
	var llmProvider LearningTasks = cfg.LLMProvider
	if llmProvider == nil && cfg.DevelopmentAIURL != "" {
		llmProvider = client.NewDevelopmentAI(cfg.DevelopmentAIURL)
	}
	if llmProvider == nil {
		llmProvider = ai.Learning{Service: aiService, ReportExtractionProgress: persistence.ReportExtractionProgress}
	}
	learning.NewExtractionWorker(persistence, llmProvider, queue, clock, idGen).Register(runner)
	learning.NewQuestionWorker(persistence, llmProvider, clock, idGen).Register(runner)
	practice.NewWorkers(persistence, llmProvider, queue, clock, idGen).Register(runner)
	application.runner = runner
	tutorService := tutor.New(application.db, aiService)
	application.backgroundTask = func(ctx context.Context) {
		runAIMaintenance(ctx, aiService, tutorService)
	}
	return nil
}
