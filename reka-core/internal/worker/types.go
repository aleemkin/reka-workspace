package worker

import (
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/reconcile"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
)

// Config encapsulates dependencies and model configurations for asynchronous workers.
type Config struct {
	Store          store.Store
	AttemptRepo    *practice.AttemptRepo
	PracticeRepo   *practice.PracticeRepo
	QuestionRepo   *curriculum.QuestionRepo
	ConceptRepo    *cognitive.ConceptRepo
	NoteRepo       *knowledge.NoteRepo
	EvaluationRepo *practice.EvaluationRepo
	ReviewLogRepo  *practice.ReviewLogRepo
	VaultRepo      *knowledge.VaultRepo
	LLMProvider    llm.LLMProvider
	ModelFast      string
	Clock          model.Clock
	IDGen          model.IDGen
	Broadcaster    *attempt.Broadcaster
	JobQueue       *jobs.JobQueue
	VaultLock      *vault.LockManager
	ReconcileSvc   *reconcile.Service
}
