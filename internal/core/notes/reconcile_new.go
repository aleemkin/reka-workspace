package notes

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aleemkin/reka/internal/core/domain/model"
	noterules "github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
)

// commitNewConcept persists a newly extracted concept, creates its initial version snapshot,
// initializes an FSRS spaced repetition schedule, and enqueues question generation.
func (s *Reconciler) commitNewConcept(
	ctx context.Context,
	noteID string,
	position int,
	item noterules.ReconciledItem,
	now int64,
) error {
	conceptID := s.idGen.NewID()
	versionID := s.idGen.NewID()

	c := &cognitive.Concept{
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
	cv := &cognitive.ConceptVersion{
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

	// Initial schedule: new concept, due immediately
	sched := &cognitive.ConceptSchedule{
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
	if err := s.store.Concepts().UpsertSchedule(ctx, sched); err != nil {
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
