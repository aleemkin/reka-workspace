// Package reconcile coordinates newly extracted concepts from LLMs against
// existing stored concepts in the vault database.
package reconcile

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/domain/notes"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// Service reconciles newly extracted concepts from LLMs against
// existing stored concepts in the vault database.
type Service struct {
	db          db.Database
	conceptRepo *cognitive.ConceptRepo
	noteRepo    *knowledge.NoteRepo
	jobQueue    *jobs.JobQueue
	idGen       model.IDGen
	clock       model.Clock
	logger      *slog.Logger
	jobRepo     *system.JobRepo
}

// NewService creates a new Service instance.
func NewService(
	db db.Database,
	conceptRepo *cognitive.ConceptRepo,
	noteRepo *knowledge.NoteRepo,
	jobQueue *jobs.JobQueue,
	idGen model.IDGen,
	clock model.Clock,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:          db,
		conceptRepo: conceptRepo,
		noteRepo:    noteRepo,
		jobQueue:    jobQueue,
		idGen:       idGen,
		clock:       clock,
		logger:      logger,
	}
}

// ApplyExtractionResults reconciles extracted concepts against note concepts and commits changes in a transaction.
func (s *Service) ApplyExtractionResults(
	ctx context.Context,
	noteID string,
	extracted []notes.ExtractedConceptInfo,
	changedSections []string,
	expectedRevision ...string,
) (*notes.ReconcileResult, error) {
	var result *notes.ReconcileResult
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		note, err := s.noteRepo.WithTx(tx).GetNoteByID(ctx, noteID)
		if err != nil {
			return err
		}
		if note == nil {
			return fmt.Errorf("note not found")
		}
		if err = db.LockVault(ctx, tx, note.VaultID); err != nil {
			return err
		}
		repo := system.NewJobRepo(s.db).WithTx(tx)
		if err = jobs.CheckLease(ctx, repo); err != nil {
			return err
		}
		note, err = s.noteRepo.WithTx(tx).GetNoteByID(ctx, noteID)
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
		transactional.conceptRepo = s.conceptRepo.WithTx(tx)
		transactional.noteRepo = s.noteRepo.WithTx(tx)
		transactional.jobRepo = repo
		result, err = transactional.apply(ctx, noteID, extracted, changedSections)
		if err != nil {
			return err
		}
		if note.CurrentRevisionID != nil {
			if err := transactional.noteRepo.UpdateRevisionExtractionState(ctx, *note.CurrentRevisionID, "done"); err != nil {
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

func (s *Service) apply(ctx context.Context, noteID string, extracted []notes.ExtractedConceptInfo, changedSections []string) (*notes.ReconcileResult, error) {
	note, err := s.noteRepo.GetNoteByID(ctx, noteID)
	if err != nil || note == nil {
		return nil, fmt.Errorf("note %q not found: %w", noteID, err)
	}

	existingWithVersions, err := s.conceptRepo.GetConceptsByNoteID(ctx, noteID)
	if err != nil {
		return nil, fmt.Errorf("fetching concepts for note: %w", err)
	}

	var existing []notes.ExistingConceptInfo
	for _, item := range existingWithVersions {
		statement := ""
		title := ""
		section := ""
		if item.Version != nil {
			statement = item.Version.Statement
			title = item.Version.Title
			type anchor struct {
				HeadingPath []string `json:"heading_path"`
			}
			var anchors []anchor
			if json.Unmarshal([]byte(item.Version.Anchors), &anchors) == nil && len(anchors) > 0 && len(anchors[0].HeadingPath) > 0 {
				section = anchors[0].HeadingPath[len(anchors[0].HeadingPath)-1]
			}
		}
		existing = append(existing, notes.ExistingConceptInfo{
			ID:        item.Concept.ID,
			Key:       item.Concept.Key,
			Title:     title,
			Statement: statement,
			Status:    item.Concept.Status,
			Section:   section,
		})
	}

	// Pure domain reconciliation
	recon := notes.ReconcileConcepts(extracted, existing, changedSections)
	now := s.clock.Now().UnixMilli()

	// 1. Process reconciled items
	for i, item := range recon.Items {
		switch item.Action {
		case notes.ActionCreateNew:
			if err := s.commitNewConcept(ctx, noteID, i, item, now); err != nil {
				return nil, err
			}
		case notes.ActionUpdate:
			if err := s.commitUpdatedConcept(ctx, item, now); err != nil {
				return nil, err
			}
		case notes.ActionNoChange:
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
	if _, err := s.conceptRepo.RecomputeKnowledgeState(ctx, noteID, now); err != nil {
		return nil, err
	}

	return &recon, nil
}
