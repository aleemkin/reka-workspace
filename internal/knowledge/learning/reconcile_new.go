package learning

import (
	"context"
	"encoding/json"
	"fmt"

	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	noterules "github.com/aleemkin/reka/internal/knowledge/learning/reconcile"
	"github.com/aleemkin/reka/internal/model"
	practicedb "github.com/aleemkin/reka/internal/practice/postgres"
)

// commitNewConcept inserts a newly discovered concept along with its initial version,
// FSRS scheduling record, and enqueues question generation if an initial question is not present.
func (s *Reconciler) commitNewConcept(
	ctx context.Context,
	noteID string,
	position int,
	item noterules.ReconciledItem,
	now int64,
) error {
	conceptID := s.idGen.NewID()
	versionID := s.idGen.NewID()

	c := &learningdb.Concept{
		ID:               conceptID,
		NoteID:           noteID,
		Key:              item.Key,
		Status:           string(model.ConceptActive),
		CurrentVersionID: versionID,
		Position:         position,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.store.Concepts().InsertConcept(ctx, c); err != nil {
		return fmt.Errorf("inserting new concept %q: %w", item.Key, err)
	}

	prerequisites, _ := json.Marshal(item.Extracted.MissingPrerequisites)
	metadata, _ := json.Marshal(item.Extracted.Generation)
	cv := &learningdb.ConceptVersion{
		MissingPrerequisites: string(prerequisites),
		GenerationMetadata:   string(metadata),
		ID:                   versionID,
		ConceptID:            conceptID,
		Version:              1,
		Title:                item.Extracted.Title,
		Statement:            item.Extracted.Statement,
		Kind:                 item.Extracted.Kind,
		Importance:           item.Extracted.Importance,
		KeyTerms:             item.Extracted.KeyTerms,
		Anchors:              item.Extracted.Anchors,
		ChangeKind:           string(model.ChangeInitial),
		SourceRevisionID:     item.Extracted.SourceRevisionID,
		CreatedAt:            now,
	}
	if err := s.store.Concepts().InsertConceptVersion(ctx, cv); err != nil {
		return fmt.Errorf("inserting concept version: %w", err)
	}

	sched := &practicedb.ConceptSchedule{
		ConceptID:                conceptID,
		Stability:                0,
		Difficulty:               0,
		DueAt:                    now,
		Reps:                     0,
		Lapses:                   0,
		State:                    string(model.StateNew),
		ActiveMisconception:      false,
		MisconceptionClearStreak: 0,
		UpdatedAt:                now,
	}
	if err := s.store.Schedules().UpsertSchedule(ctx, sched); err != nil {
		return fmt.Errorf("inserting initial schedule: %w", err)
	}

	validInitial, err := s.commitInitialQuestion(ctx, noteID, conceptID, versionID, item, now)
	if err != nil {
		return err
	}
	if !validInitial && s.jobQueue != nil {
		payload := map[string]string{
			"concept_id": conceptID,
		}
		if err := s.jobQueue.EnqueueTx(ctx, s.store.Jobs(), "generate_questions", model.JobPriorityBackground, payload, "gen_q:"+conceptID+":"+versionID, 0); err != nil {
			return err
		}
	}

	return nil
}
