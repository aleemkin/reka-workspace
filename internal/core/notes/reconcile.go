package notes

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	noterules "github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/store"
)

// Reconciler reconciles newly extracted concepts from LLMs against
// existing stored concepts in the vault database.
type Reconciler struct {
	store    *store.Store
	jobQueue *jobs.JobQueue
	idGen    model.IDGen
	clock    model.Clock
	logger   *slog.Logger
}

// NewReconciler constructs extraction commits on the shared store.
func NewReconciler(st *store.Store, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock, logger *slog.Logger) *Reconciler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Reconciler{store: st, jobQueue: jobQueue, idGen: idGen, clock: clock, logger: logger}
}

// ApplyExtractionResults reconciles extracted concepts against note concepts and commits changes in a transaction.
func (s *Reconciler) ApplyExtractionResults(
	ctx context.Context,
	noteID string,
	extracted []noterules.ExtractedConceptInfo,
	expectedRevision ...string,
) (*noterules.ReconcileResult, error) {
	var result *noterules.ReconcileResult
	err := s.store.WriteTx(ctx, func(tx *store.Store) error {
		note, err := tx.Notes().GetNoteByID(ctx, noteID)
		if err != nil {
			return err
		}
		if note == nil {
			return fmt.Errorf("note not found")
		}
		if err = tx.Vaults().LockVault(ctx, note.VaultID); err != nil {
			return err
		}
		repo := tx.Jobs()
		if err = jobs.CheckLease(ctx, repo); err != nil {
			return err
		}
		note, err = tx.Notes().GetNoteByID(ctx, noteID)
		if err != nil {
			return err
		}
		if job := jobs.CurrentJob(ctx); job != nil {
			committed, err := repo.DomainCommitted(ctx, job.ID)
			if err != nil {
				return err
			}
			if committed {
				return nil
			}
		}
		if len(expectedRevision) > 0 && (note.CurrentRevisionID == nil || *note.CurrentRevisionID != expectedRevision[0]) {
			return nil
		}
		// Every extracted concept must still refer to the current note revision.
		for _, item := range extracted {
			if item.SourceRevisionID != "" && (note.CurrentRevisionID == nil || item.SourceRevisionID != *note.CurrentRevisionID) {
				return nil
			}
		}
		transactional := *s
		transactional.store = tx
		result, err = transactional.apply(ctx, noteID, extracted)
		if err != nil {
			return err
		}
		if note.CurrentRevisionID != nil {
			if err := transactional.store.Notes().UpdateRevisionExtractionState(ctx, *note.CurrentRevisionID, "done"); err != nil {
				return err
			}
		}
		if job := jobs.CurrentJob(ctx); job != nil {
			return repo.MarkDomainCommitted(ctx, job.ID, job.ClaimToken, time.Now().UnixMilli())
		}
		return nil
	})
	if err == nil && s.jobQueue != nil {
		s.jobQueue.Notify()
	}
	return result, err
}

func (s *Reconciler) apply(ctx context.Context, noteID string, extracted []noterules.ExtractedConceptInfo) (*noterules.ReconcileResult, error) {
	note, err := s.store.Notes().GetNoteByID(ctx, noteID)
	if err != nil || note == nil {
		return nil, fmt.Errorf("note %q not found: %w", noteID, err)
	}

	existingWithVersions, err := s.store.Concepts().GetConceptsByNoteID(ctx, noteID)
	if err != nil {
		return nil, fmt.Errorf("fetching concepts for note: %w", err)
	}

	var existing []noterules.ExistingConceptInfo
	for _, item := range existingWithVersions {
		statement := ""
		title := ""
		if item.Version != nil {
			statement = item.Version.Statement
			title = item.Version.Title
		}
		existing = append(existing, noterules.ExistingConceptInfo{
			ID:        item.Concept.ID,
			Key:       item.Concept.Key,
			Title:     title,
			Statement: statement,
			Status:    item.Concept.Status,
		})
	}

	// Pure domain reconciliation
	recon := noterules.ReconcileConcepts(extracted, existing)
	now := s.clock.Now().UnixMilli()

	// 1. Process reconciled items
	for i, item := range recon.Items {
		switch item.Action {
		case noterules.ActionCreateNew:
			if err := s.commitNewConcept(ctx, noteID, i, item, now); err != nil {
				return nil, err
			}
		case noterules.ActionUpdate:
			if err := s.commitUpdatedConcept(ctx, item, now); err != nil {
				return nil, err
			}
		case noterules.ActionNoChange:
			if err := s.commitUnchangedConcept(ctx, item, now); err != nil {
				return nil, err
			}
		}
	}

	// 2. Retire unmatched concepts
	if err := s.retireConcepts(ctx, recon.RetiredIDs, now); err != nil {
		return nil, err
	}

	// 3. Recompute knowledge state for note
	if _, err := s.store.Concepts().RecomputeKnowledgeState(ctx, noteID, now); err != nil {
		return nil, err
	}

	return &recon, nil
}
