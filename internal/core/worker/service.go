package worker

import (
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/service/reconcile"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/practice"
)

// Config supplies the store and external dependencies for background work.
type Config struct {
	Store       *store.Store
	LLMProvider llm.LLMProvider
	Clock       model.Clock
	IDGen       model.IDGen
	JobQueue    *jobs.JobQueue
}

// Service coordinates all asynchronous background workers.
type Service struct {
	attemptRepo   *practice.AttemptRepo
	questionRepo  *curriculum.QuestionRepo
	conceptRepo   *cognitive.ConceptRepo
	noteRepo      *knowledge.NoteRepo
	evalRepo      *practice.EvaluationRepo
	reviewLogRepo *practice.ReviewLogRepo
	vaultRepo     *knowledge.VaultRepo
	llmProvider   llm.LLMProvider
	clock         model.Clock
	idGen         model.IDGen
	jobQueue      *jobs.JobQueue
	reconcileSvc  *reconcile.Service
}

// NewService constructs a new Worker Service from configuration.
func NewService(cfg Config) *Service {
	if cfg.Clock == nil {
		cfg.Clock = model.RealClock{}
	}
	if cfg.IDGen == nil {
		cfg.IDGen = model.NewULIDGen()
	}

	service := &Service{
		attemptRepo:   cfg.Store.Attempts(),
		questionRepo:  cfg.Store.Questions(),
		conceptRepo:   cfg.Store.Concepts(),
		noteRepo:      cfg.Store.Notes(),
		evalRepo:      cfg.Store.Evaluations(),
		reviewLogRepo: cfg.Store.ReviewLogs(),
		vaultRepo:     cfg.Store.Vaults(),
		llmProvider:   cfg.LLMProvider,
		clock:         cfg.Clock,
		idGen:         cfg.IDGen,
		jobQueue:      cfg.JobQueue,
	}

	service.reconcileSvc = reconcile.NewService(cfg.Store.DB(), service.conceptRepo, service.noteRepo, cfg.JobQueue, cfg.IDGen, cfg.Clock, nil)

	return service
}

// Register registers all job handlers onto the background job runner.
func (service *Service) Register(runner *jobs.Runner) {
	runner.RegisterHandler("extract_note", service.HandleExtractNote)
	runner.OnDead("extract_note", service.ExtractionDied)
	runner.RegisterHandler("evaluate_attempt", service.HandleEvaluateAttempt)
	runner.RegisterHandler("generate_questions", service.HandleGenerateQuestions)
}
