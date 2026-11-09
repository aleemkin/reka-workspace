package learning

import (
	"context"
	"fmt"
	"log/slog"

	noterules "github.com/aleemkin/reka/internal/knowledge/learning/reconcile"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

// Reconciler manages atomic synchronization between extracted concept models and persisted database entities.
type Reconciler struct {
	store    *store.Store
	jobQueue *jobs.JobQueue
	idGen    model.IDGen
	clock    model.Clock
	logger   *slog.Logger
}

// NewReconciler constructs a new Reconciler instance with the specified dependencies.
func NewReconciler(st *store.Store, jobQueue *jobs.JobQueue, idGen model.IDGen, clock model.Clock, logger *slog.Logger) *Reconciler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Reconciler{store: st, jobQueue: jobQueue, idGen: idGen, clock: clock, logger: logger}
}

// ApplyExtractionResults applies newly extracted concept definitions to a note within an isolated transaction.
// It verifies job claims, revision matches, updates concept versions and schedules, and marks the revision done.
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
		if err = jobs.CheckClaim(ctx, repo); err != nil {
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
			return repo.MarkDomainCommitted(ctx, job.ID, job.ClaimToken)
		}
		return nil
	})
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

	recon := noterules.ReconcileConcepts(extracted, existing)
	now := s.clock.Now().UnixMilli()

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

	if err := s.retireConcepts(ctx, recon.RetiredIDs, now); err != nil {
		return nil, err
	}

	if _, err := s.store.Schedules().RecomputeKnowledgeState(ctx, noteID, now); err != nil {
		return nil, err
	}

	return &recon, nil
}
