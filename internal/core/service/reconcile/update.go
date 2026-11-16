package reconcile

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
)

// commitUpdatedConcept persists an incremental revision for an existing concept,
// bumping its version and making major changes due for review.
func (s *Service) commitUpdatedConcept(
	ctx context.Context,
	item notes.ReconciledItem,
	now int64,
) error {
	conceptID := item.MatchedID
	latestVer, err := s.conceptRepo.GetLatestConceptVersion(ctx, conceptID)
	if err != nil {
		return err
	}
	nextVerNum := 1
	if latestVer != nil {
		nextVerNum = latestVer.Version + 1
	}

	newVersionID := s.idGen.NewID()
	prerequisites, _ := json.Marshal(item.Extracted.MissingPrerequisites)
	metadata, _ := json.Marshal(item.Extracted.Generation)
	cv := &cognitive.ConceptVersion{
		MissingPrerequisites: string(prerequisites),
		GenerationMetadata:   string(metadata),
		ID:                   newVersionID,
		ConceptID:            conceptID,
		Version:              nextVerNum,
		Title:                item.Extracted.Title,
		Statement:            item.Extracted.Statement,
		Kind:                 item.Extracted.Kind,
		Importance:           item.Extracted.Importance,
		KeyTerms:             item.Extracted.KeyTerms,
		Anchors:              item.Extracted.Anchors,
		ChangeKind:           item.ChangeKind,
		SourceRevisionID:     item.Extracted.SourceRevisionID,
		CreatedAt:            now,
	}
	if err := s.conceptRepo.InsertConceptVersion(ctx, cv); err != nil {
		return fmt.Errorf("inserting updated concept version: %w", err)
	}

	concept, err := s.conceptRepo.GetConceptByID(ctx, conceptID)
	if err != nil {
		return err
	}
	if concept != nil {
		concept.CurrentVersionID = newVersionID
		concept.Status = string(model.ConceptActive)
		concept.UpdatedAt = now
		if err := s.conceptRepo.UpdateConcept(ctx, concept); err != nil {
			return err
		}
	}

	// If major change: reset due date to now and trigger fresh question generation
	if item.ChangeKind == "major" {
		sched, err := s.conceptRepo.GetSchedule(ctx, conceptID)
		if err != nil {
			return err
		}
		if sched != nil {
			sched.DueAt = now
			sched.UpdatedAt = now
			if err := s.conceptRepo.UpsertSchedule(ctx, sched); err != nil {
				return err
			}
		}
	}

	if concept == nil {
		return fmt.Errorf("updated concept is missing")
	}
	validInitial, err := s.commitInitialQuestion(ctx, concept.NoteID, conceptID, newVersionID, item, now)
	if err != nil {
		return err
	}
	if !validInitial && s.jobQueue != nil {
		return s.jobQueue.EnqueueTx(ctx, s.jobRepo, "generate_questions", model.JobPriorityBackground, map[string]string{"concept_id": conceptID}, "genq:"+conceptID+":"+newVersionID, 0)
	}

	return nil
}

// commitUnchangedConcept verifies that an existing identical concept is marked active (reviving it if needed).
func (s *Service) commitUnchangedConcept(
	ctx context.Context,
	item notes.ReconciledItem,
	now int64,
) error {
	concept, err := s.conceptRepo.GetConceptByID(ctx, item.MatchedID)
	if err != nil {
		return err
	}
	if concept != nil && concept.Status != string(model.ConceptActive) {
		concept.Status = string(model.ConceptActive)
		concept.UpdatedAt = now
		if err := s.conceptRepo.UpdateConcept(ctx, concept); err != nil {
			return err
		}
	}
	return nil
}

// retireConcepts transitions concepts absent from the complete extraction into the retired status.
func (s *Service) retireConcepts(
	ctx context.Context,
	retiredIDs []string,
	now int64,
) error {
	for _, retiredID := range retiredIDs {
		concept, err := s.conceptRepo.GetConceptByID(ctx, retiredID)
		if err != nil {
			return err
		}
		if concept != nil {
			concept.Status = string(model.ConceptRetired)
			concept.UpdatedAt = now
			if err := s.conceptRepo.UpdateConcept(ctx, concept); err != nil {
				return fmt.Errorf("retiring concept %q: %w", retiredID, err)
			}
		}
	}
	return nil
}
