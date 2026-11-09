package learning

import (
	"context"

	"github.com/aleemkin/reka/internal/knowledge/learning/content"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

type Extractor interface {
	ExtractConcepts(context.Context, string, string, []content.ExistingConceptRef) (*content.ExtractionResponse, error)
}

type ExtractionWorker struct {
	store       *store.Store
	llmProvider Extractor
	reconciler  *Reconciler
}

func NewExtractionWorker(st *store.Store, provider Extractor, queue *jobs.JobQueue, clock model.Clock, ids model.IDGen) *ExtractionWorker {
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
