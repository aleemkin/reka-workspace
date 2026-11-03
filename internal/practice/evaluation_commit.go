package practice

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	llm "github.com/aleemkin/reka/internal/ai/llm"
	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/practice/fsrs"
	evaluation "github.com/aleemkin/reka/internal/practice/grading"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

func (worker *Workers) commitEvaluation(
	ctx context.Context,
	attempt *repository.Attempt,
	concept *learningdb.Concept,
	conceptVersion *learningdb.ConceptVersion,
	questionVersion *learningdb.QuestionVersion,
	note *knowledge.Note,
	settings *vaultdb.VaultSettings,
	evaluationResult evaluation.EvaluationResult,
	modelName string,
	generation learning.GenerationMetadata,
) error {
	now := worker.clock.Now()
	nowMS := now.UnixMilli()

	evalID := worker.idGen.NewID()
	pointsJSON, _ := json.Marshal(evaluationResult.Points)
	hit, missed := []string{}, []string{}
	for _, point := range evaluationResult.Points {
		if string(point.Verdict) == "hit" {
			hit = append(hit, point.ID)
		} else {
			missed = append(missed, point.ID)
		}
	}
	hitJSON, _ := json.Marshal(hit)
	missedJSON, _ := json.Marshal(missed)
	misconTagsJSON, _ := json.Marshal(evaluationResult.MisconductTags)

	metadata, _ := json.Marshal(generation)
	evalRecord := &repository.Evaluation{
		GenerationMetadata: string(metadata),
		ID:                 evalID,
		AttemptID:          attempt.ID,
		Version:            1,
		IsCurrent:          true,
		Overall:            string(evaluationResult.Overall),
		Coverage:           evaluationResult.Coverage,
		Rating:             int(evaluationResult.Rating),
		RatingSource:       string(evaluationResult.RatingSource),
		ContradictionKind:  string(evaluationResult.ContradictionKind),
		MisconceptionTags:  string(misconTagsJSON),
		Explanation:        evaluationResult.FeedbackSpoken,
		FeedbackSpoken:     &evaluationResult.FeedbackSpoken,
		Detail:             string(pointsJSON),
		NeedsReview:        evaluationResult.NeedsReview,
		NeedsReviewReason:  &evaluationResult.NeedsReviewReason,
		Model:              &modelName,
		PromptVersion:      new(llm.TaskVersion(ctx)),
		CreatedAt:          nowMS,
	}

	err := worker.store.WriteTx(ctx, func(tx *store.Store) error {
		if err := tx.Vaults().LockVault(ctx, attempt.VaultID); err != nil {
			return err
		}
		if err := jobs.CheckClaim(ctx, tx.Jobs()); err != nil {
			return err
		}
		evaluations := tx.Evaluations()
		reviewLogs := tx.ReviewLogs()
		concepts := tx.Concepts()
		attempts := tx.Attempts()
		current, err := attempts.GetAttemptByID(ctx, attempt.ID)
		if err != nil {
			return err
		}
		if current == nil {
			return fmt.Errorf("attempt disappeared")
		}
		if current.PipelineState == string(model.PipeEvaluated) {
			return nil
		}
		if current.Rev != attempt.Rev {
			return fmt.Errorf("attempt changed during evaluation")
		}
		previous, err := evaluations.GetCurrentEvaluationByAttemptID(ctx, attempt.ID)
		if err != nil {
			return err
		}
		if previous != nil {
			return attempts.UpdateAttemptState(ctx, attempt.ID, string(model.PipeEvaluated), nil)
		}
		currentConcept, err := concepts.GetConceptByID(ctx, concept.ID)
		if err != nil {
			return err
		}
		if currentConcept == nil || currentConcept.CurrentVersionID != conceptVersion.ID {
			return fmt.Errorf("concept changed during evaluation")
		}
		currentNote, err := validateEvaluationRelations(ctx, tx, current, currentConcept, conceptVersion, questionVersion)
		if err != nil {
			return err
		}
		if !currentNote.SameRevision(note) {
			return fmt.Errorf("note changed during evaluation")
		}
		settings, err = tx.Vaults().GetSettings(ctx, attempt.VaultID)
		if err != nil {
			return err
		}
		if settings == nil {
			return fmt.Errorf("vault settings disappeared")
		}
		schedule, err := tx.Schedules().GetSchedule(ctx, concept.ID)
		if err != nil {
			return err
		}
		if schedule == nil {
			schedule = &repository.ConceptSchedule{
				ConceptID: concept.ID,
				State:     string(model.StateNew),
			}
		}

		scheduler := buildFSRSScheduler(settings)
		memoryBefore := fsrs.Card{
			Stability:  schedule.Stability,
			Difficulty: schedule.Difficulty,
			State:      fsrs.State(schedule.State),
			Reps:       schedule.Reps,
			Lapses:     schedule.Lapses,
		}
		if schedule.LastReviewedAt != nil {
			memoryBefore.LastReview = time.UnixMilli(*schedule.LastReviewedAt).UTC()
		}

		seed := hashSeed(attempt.ID, concept.ID)
		nextMemoryState, info := scheduler.Next(memoryBefore, fsrs.Rating(evaluationResult.Rating), now, seed)

		reviewLogID := worker.idGen.NewID()
		reviewLog := &repository.ReviewLog{
			ID:               reviewLogID,
			ConceptID:        concept.ID,
			AttemptID:        &attempt.ID,
			Rating:           int(evaluationResult.Rating),
			Source:           string(model.ReviewAttempt),
			ReviewedAt:       nowMS,
			ElapsedDays:      info.Elapsed,
			StateBefore:      string(memoryBefore.State),
			StabilityBefore:  info.SBefore,
			DifficultyBefore: info.DBefore,
			Retrievability:   &info.R,
			StabilityAfter:   info.SAfter,
			DifficultyAfter:  info.DAfter,
			IntervalDays:     info.Interval,
			ParamsVersion:    settings.FsrsVersion,
		}

		conceptResultID := worker.idGen.NewID()
		conceptResult := &repository.ConceptResult{
			ID:                conceptResultID,
			EvaluationID:      evalID,
			AttemptID:         attempt.ID,
			ConceptID:         concept.ID,
			ConceptVersionID:  conceptVersion.ID,
			Overall:           string(evaluationResult.Overall),
			Coverage:          evaluationResult.Coverage,
			Rating:            int(evaluationResult.Rating),
			PointsHit:         string(hitJSON),
			PointsMissed:      string(missedJSON),
			ContradictionKind: string(evaluationResult.ContradictionKind),
			ReviewLogID:       &reviewLogID,
		}

		schedUpdate := computeScheduleUpdate(schedule, nextMemoryState, info, evaluationResult, now, nowMS)

		if err := evaluations.InsertEvaluation(ctx, evalRecord); err != nil {
			return fmt.Errorf("inserting evaluation: %w", err)
		}
		if err := reviewLogs.InsertReviewLog(ctx, reviewLog); err != nil {
			return fmt.Errorf("inserting review log: %w", err)
		}
		if err := evaluations.InsertConceptResult(ctx, conceptResult); err != nil {
			return fmt.Errorf("inserting concept result: %w", err)
		}
		if err := tx.Schedules().UpsertSchedule(ctx, schedUpdate); err != nil {
			return fmt.Errorf("updating concept schedule: %w", err)
		}
		if _, err := tx.Schedules().RecomputeKnowledgeState(ctx, attempt.NoteID, nowMS); err != nil {
			return fmt.Errorf("recomputing note knowledge state: %w", err)
		}
		if err := attempts.UpdateAttemptState(ctx, attempt.ID, string(model.PipeEvaluated), nil); err != nil {
			return fmt.Errorf("updating attempt state: %w", err)
		}
		if worker.jobQueue != nil {
			if err := worker.jobQueue.EnqueueTx(ctx, tx.Jobs(), "generate_questions", model.JobPriorityBackground, map[string]string{"concept_id": concept.ID}, "genq:"+concept.ID+":"+attempt.ID, 0); err != nil {
				return err
			}
		}
		return jobs.MarkDomainCommitted(ctx, tx.Jobs())
	})
	if err != nil {
		return err
	}
	if attempt.SubmittedAt != nil {
		telemetry.FeedbackLatency(ctx, now.Sub(time.UnixMilli(*attempt.SubmittedAt)))
	}
	return nil
}
