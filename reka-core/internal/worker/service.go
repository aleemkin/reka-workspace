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
	cardRepo      *knowledge.CardRepo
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
	promptWorker     *PromptWorker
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
		if cfg.CardRepo == nil {
			cfg.CardRepo = cfg.Store.Cards()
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

	s := &Service{
		attemptRepo:   cfg.AttemptRepo,
		practiceRepo:  cfg.PracticeRepo,
		questionRepo:  cfg.QuestionRepo,
		conceptRepo:   cfg.ConceptRepo,
		cardRepo:      cfg.CardRepo,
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

	s.ingestionWorker = NewIngestionWorker(s)
	s.promptWorker = NewPromptWorker(s)
	s.evaluationWorker = NewEvaluationWorker(s)

	return s
}

// Register registers all job handlers onto the background job runner.
func (s *Service) Register(runner *jobs.Runner) {
	runner.RegisterHandler("extract_card", s.HandleExtractCard)
	runner.RegisterHandler("evaluate_attempt", s.HandleEvaluateAttempt)
	runner.RegisterHandler("generate_questions", s.HandleGenerateQuestions)
}

// IngestionWorker returns the dedicated IngestionWorker.
func (s *Service) IngestionWorker() *IngestionWorker {
	return s.ingestionWorker
}

// PromptWorker returns the dedicated PromptWorker.
func (s *Service) PromptWorker() *PromptWorker {
	return s.promptWorker
}

// EvaluationWorker returns the dedicated EvaluationWorker.
func (s *Service) EvaluationWorker() *EvaluationWorker {
	return s.evaluationWorker
}

// HandleExtractCard delegates to IngestionWorker.
func (s *Service) HandleExtractCard(ctx context.Context, payload []byte) error {
	return s.ingestionWorker.HandleExtractCard(ctx, payload)
}

// HandleGenerateQuestions delegates to PromptWorker.
func (s *Service) HandleGenerateQuestions(ctx context.Context, payload []byte) error {
	return s.promptWorker.HandleGenerateQuestions(ctx, payload)
}

// HandleEvaluateAttempt delegates to EvaluationWorker.
func (s *Service) HandleEvaluateAttempt(ctx context.Context, payload []byte) error {
	return s.evaluationWorker.HandleEvaluateAttempt(ctx, payload)
}
