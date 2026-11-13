package worker

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/domain/evaluation"
	"github.com/aleemkin/reka/internal/core/domain/fsrs"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/practice"
	"github.com/aleemkin/reka/internal/core/store/system"
)

func (worker *Service) commitEvaluation(
	ctx context.Context,
	attempt *practice.Attempt,
	concept *cognitive.Concept,
	conceptVersion *cognitive.ConceptVersion,
	questionVersion *curriculum.QuestionVersion,
	note *knowledge.Note,
	settings *knowledge.VaultSettings,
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
	evalRecord := &practice.Evaluation{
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
		PromptVersion:      strPtr(llm.TaskVersion(ctx)),
		CreatedAt:          nowMS,
	}

	err := worker.evalRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		if err := db.LockVault(ctx, tx, attempt.VaultID); err != nil {
			return err
		}
		if err := jobs.CheckLease(ctx, system.NewJobRepo(worker.evalRepo.DB()).WithTx(tx)); err != nil {
			return err
		}
		evaluations := worker.evalRepo.WithTx(tx)
		reviewLogs := worker.reviewLogRepo.WithTx(tx)
		concepts := worker.conceptRepo.WithTx(tx)
		attempts := worker.attemptRepo.WithTx(tx)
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
		currentNote, err := worker.validateEvaluationRelations(ctx, tx, current, currentConcept, conceptVersion, questionVersion)
		if err != nil {
			return err
		}
		if !sameRevision(currentNote.CurrentRevisionID, note.CurrentRevisionID) {
			return fmt.Errorf("note changed during evaluation")
		}
		settings, err = worker.vaultRepo.WithTx(tx).GetSettings(ctx, attempt.VaultID)
		if err != nil {
			return err
		}
		if settings == nil {
			return fmt.Errorf("vault settings disappeared")
		}
		schedule, err := concepts.GetSchedule(ctx, concept.ID)
		if err != nil {
			return err
		}
		if schedule == nil {
			schedule = &cognitive.ConceptSchedule{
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
		reviewLog := &practice.ReviewLog{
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
		conceptResult := &practice.ConceptResult{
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
		if err := concepts.UpsertSchedule(ctx, schedUpdate); err != nil {
			return fmt.Errorf("updating concept schedule: %w", err)
		}
		if _, err := concepts.RecomputeKnowledgeState(ctx, attempt.NoteID, nowMS); err != nil {
			return fmt.Errorf("recomputing note knowledge state: %w", err)
		}
		if err := attempts.UpdateAttemptState(ctx, attempt.ID, string(model.PipeEvaluated), nil); err != nil {
			return fmt.Errorf("updating attempt state: %w", err)
		}
		if worker.jobQueue != nil {
			if err := worker.jobQueue.EnqueueTx(ctx, worker.jobQueue.Repo.WithTx(tx), "generate_questions", model.JobPriorityBackground, map[string]string{"concept_id": concept.ID}, "genq:"+concept.ID+":"+attempt.ID, 0); err != nil {
				return err
			}
		}
		return markDomainCommitted(ctx, system.NewJobRepo(worker.evalRepo.DB()).WithTx(tx))
	})
	if err != nil {
		return err
	}
	if worker.jobQueue != nil {
		worker.jobQueue.Notify()
	}

	return nil
}
