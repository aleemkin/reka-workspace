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
	Clock          model.Clock
	IDGen          model.IDGen
	JobQueue       *jobs.JobQueue
	ReconcileSvc   *reconcile.Service
}
