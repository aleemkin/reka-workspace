package worker

import (
	"context"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/reconcile"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
)

// Service coordinates all asynchronous background workers.
type Service struct {
	attemptRepo   *practice.AttemptRepo
	practiceRepo  *practice.PracticeRepo
	questionRepo  *curriculum.QuestionRepo
	conceptRepo   *cognitive.ConceptRepo
	noteRepo      *knowledge.NoteRepo
	evalRepo      *practice.EvaluationRepo
	reviewLogRepo *practice.ReviewLogRepo
	vaultRepo     *knowledge.VaultRepo
	llmProvider   llm.LLMProvider
	modelFast     string
	clock         model.Clock
	idGen         model.IDGen
	broadcaster   *attempt.Broadcaster
	jobQueue      *jobs.JobQueue
	vaultLock     *vault.LockManager
	reconcileSvc  *reconcile.Service

	ingestionWorker  *IngestionWorker
	questionWorker   *QuestionWorker
	evaluationWorker *EvaluationWorker
}

// NewService constructs a new Worker Service from configuration.
func NewService(cfg Config) *Service {
	if cfg.Store != nil {
		if cfg.AttemptRepo == nil {
			cfg.AttemptRepo = cfg.Store.Attempts()
		}
		if cfg.PracticeRepo == nil {
			cfg.PracticeRepo = cfg.Store.Practice()
		}
		if cfg.QuestionRepo == nil {
			cfg.QuestionRepo = cfg.Store.Questions()
		}
		if cfg.ConceptRepo == nil {
			cfg.ConceptRepo = cfg.Store.Concepts()
		}
		if cfg.NoteRepo == nil {
			cfg.NoteRepo = cfg.Store.Notes()
		}
		if cfg.EvaluationRepo == nil {
			cfg.EvaluationRepo = cfg.Store.Evaluations()
		}
		if cfg.ReviewLogRepo == nil {
			cfg.ReviewLogRepo = cfg.Store.ReviewLogs()
		}
		if cfg.VaultRepo == nil {
			cfg.VaultRepo = cfg.Store.Vaults()
		}
	}
	if cfg.Broadcaster == nil {
		cfg.Broadcaster = attempt.NewBroadcaster()
	}
	if cfg.Clock == nil {
		cfg.Clock = model.RealClock{}
	}
	if cfg.IDGen == nil {
		cfg.IDGen = model.NewULIDGen()
	}

	service := &Service{
		attemptRepo:   cfg.AttemptRepo,
		practiceRepo:  cfg.PracticeRepo,
		questionRepo:  cfg.QuestionRepo,
		conceptRepo:   cfg.ConceptRepo,
		noteRepo:      cfg.NoteRepo,
		evalRepo:      cfg.EvaluationRepo,
		reviewLogRepo: cfg.ReviewLogRepo,
		vaultRepo:     cfg.VaultRepo,
		llmProvider:   cfg.LLMProvider,
		modelFast:     cfg.ModelFast,
		clock:         cfg.Clock,
		idGen:         cfg.IDGen,
		broadcaster:   cfg.Broadcaster,
		jobQueue:      cfg.JobQueue,
		vaultLock:     cfg.VaultLock,
		reconcileSvc:  cfg.ReconcileSvc,
	}

	service.ingestionWorker = NewIngestionWorker(service)
	service.questionWorker = NewQuestionWorker(service)
	service.evaluationWorker = NewEvaluationWorker(service)

	return service
}

// Register registers all job handlers onto the background job runner.
func (service *Service) Register(runner *jobs.Runner) {
	runner.RegisterHandler("extract_note", service.HandleExtractNote)
	runner.RegisterHandler("evaluate_attempt", service.HandleEvaluateAttempt)
	runner.RegisterHandler("generate_questions", service.HandleGenerateQuestions)
}

// IngestionWorker returns the dedicated IngestionWorker.
func (service *Service) IngestionWorker() *IngestionWorker {
	return service.ingestionWorker
}

// QuestionWorker returns the dedicated QuestionWorker.
func (service *Service) QuestionWorker() *QuestionWorker {
	return service.questionWorker
}

// EvaluationWorker returns the dedicated EvaluationWorker.
func (service *Service) EvaluationWorker() *EvaluationWorker {
	return service.evaluationWorker
}

// HandleExtractNote delegates to IngestionWorker.
func (service *Service) HandleExtractNote(ctx context.Context, payload []byte) error {
	return service.ingestionWorker.HandleExtractNote(ctx, payload)
}

// HandleGenerateQuestions delegates to QuestionWorker.
func (service *Service) HandleGenerateQuestions(ctx context.Context, payload []byte) error {
	return service.questionWorker.HandleGenerateQuestions(ctx, payload)
}

// HandleEvaluateAttempt delegates to EvaluationWorker.
func (service *Service) HandleEvaluateAttempt(ctx context.Context, payload []byte) error {
	return service.evaluationWorker.HandleEvaluateAttempt(ctx, payload)
}
