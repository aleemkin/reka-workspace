package learning

import (
	"context"
	"encoding/json"
	"fmt"

	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	noterules "github.com/aleemkin/reka/internal/knowledge/learning/reconcile"
	"github.com/aleemkin/reka/internal/model"
)

func (s *Reconciler) commitUpdatedConcept(
	ctx context.Context,
	item noterules.ReconciledItem,
	now int64,
) error {
	conceptID := item.MatchedID
	latestVer, err := s.store.Concepts().GetLatestConceptVersion(ctx, conceptID)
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
	cv := &learningdb.ConceptVersion{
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
	if err := s.store.Concepts().InsertConceptVersion(ctx, cv); err != nil {
		return fmt.Errorf("inserting updated concept version: %w", err)
	}

	concept, err := s.store.Concepts().GetConceptByID(ctx, conceptID)
	if err != nil {
		return err
	}
	if concept != nil {
		concept.CurrentVersionID = newVersionID
		concept.Status = string(model.ConceptActive)
		concept.UpdatedAt = now
		if err := s.store.Concepts().UpdateConcept(ctx, concept); err != nil {
			return err
		}
	}

	if item.ChangeKind == "major" {
		sched, err := s.store.Schedules().GetSchedule(ctx, conceptID)
		if err != nil {
			return err
		}
		if sched != nil {
			sched.DueAt = now
			sched.UpdatedAt = now
			if err := s.store.Schedules().UpsertSchedule(ctx, sched); err != nil {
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
		return s.jobQueue.EnqueueTx(ctx, s.store.Jobs(), "generate_questions", model.JobPriorityBackground, map[string]string{"concept_id": conceptID}, "genq:"+conceptID+":"+newVersionID, 0)
	}

	return nil
}

func (s *Reconciler) commitUnchangedConcept(
	ctx context.Context,
	item noterules.ReconciledItem,
	now int64,
) error {
	concept, err := s.store.Concepts().GetConceptByID(ctx, item.MatchedID)
	if err != nil {
		return err
	}
	if concept != nil && concept.Status != string(model.ConceptActive) {
		concept.Status = string(model.ConceptActive)
		concept.UpdatedAt = now
		if err := s.store.Concepts().UpdateConcept(ctx, concept); err != nil {
			return err
		}
	}
	return nil
}

func (s *Reconciler) retireConcepts(
	ctx context.Context,
	retiredIDs []string,
	now int64,
) error {
	for _, retiredID := range retiredIDs {
		concept, err := s.store.Concepts().GetConceptByID(ctx, retiredID)
		if err != nil {
			return err
		}
		if concept != nil {
			concept.Status = string(model.ConceptRetired)
			concept.UpdatedAt = now
			if err := s.store.Concepts().UpdateConcept(ctx, concept); err != nil {
				return fmt.Errorf("retiring concept %q: %w", retiredID, err)
			}
		}
	}
	return nil
}
