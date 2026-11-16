package notes

import (
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/store"
)

// ExtractionWorker extracts and reconciles concepts from immutable revisions.
type ExtractionWorker struct {
	store       *store.Store
	llmProvider llm.LLMProvider
	reconciler  *Reconciler
}

func NewExtractionWorker(st *store.Store, provider llm.LLMProvider, queue *jobs.JobQueue, clock model.Clock, ids model.IDGen) *ExtractionWorker {
	if clock == nil {
		clock = model.RealClock{}
	}
	if ids == nil {
		ids = model.NewULIDGen()
	}
	return &ExtractionWorker{store: st, llmProvider: provider, reconciler: NewReconciler(st, queue, ids, clock, nil)}
}

func (w *ExtractionWorker) Register(runner *jobs.Runner) {
	runner.RegisterHandler("extract_note", w.HandleExtractNote)
	runner.OnDead("extract_note", w.ExtractionDied)
}
