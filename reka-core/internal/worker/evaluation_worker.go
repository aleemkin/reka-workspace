package worker

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/evaluation"
	"github.com/aleemkin/reka-core/internal/domain/fsrs"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm/tasks"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// EvaluationWorker processes interactive retrieval attempt evaluations.
// (Job kind: "evaluate_attempt").
type EvaluationWorker struct {
	svc *Service
}

// NewEvaluationWorker creates a new EvaluationWorker.
func NewEvaluationWorker(svc *Service) *EvaluationWorker {
	return &EvaluationWorker{svc: svc}
}

// Handle processes an evaluate_attempt job payload.
func (w *EvaluationWorker) Handle(ctx context.Context, payload []byte) error {
	return w.HandleEvaluateAttempt(ctx, payload)
}

// HandleEvaluateAttempt evaluates answer transcripts using LLM Judge, applies grading policy,
// updates FSRS concept memory stability, and broadcasts updates to long-polling clients.
func (w *EvaluationWorker) HandleEvaluateAttempt(ctx context.Context, payload []byte) error {
	var req struct {
		AttemptID string `json:"attempt_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling evaluate_attempt payload: %w", err)
	}

	if committed, err := w.svc.domainCommitted(ctx); err != nil {
		return err
	} else if committed {
		return nil
	}

	attempt, err := w.svc.attemptRepo.GetAttemptByID(ctx, req.AttemptID)
	if err != nil || attempt == nil {
		return fmt.Errorf("attempt not found: %s", req.AttemptID)
	}

	if attempt.PipelineState == string(model.PipeEvaluated) {
		return nil
	}

	qv, err := w.svc.questionRepo.GetQuestionVersionByID(ctx, attempt.QuestionVersionID)
	if err != nil || qv == nil {
		return fmt.Errorf("question version not found: %s", attempt.QuestionVersionID)
	}

	concept, err := w.svc.conceptRepo.GetConceptByID(ctx, attempt.ConceptID)
	if err != nil || concept == nil {
		return fmt.Errorf("concept not found: %s", attempt.ConceptID)
	}

	conceptVersion, err := w.svc.conceptRepo.GetLatestConceptVersion(ctx, attempt.ConceptID)
	if err != nil || conceptVersion == nil {
		return fmt.Errorf("concept version not found: %s", attempt.ConceptID)
	}

	card, err := w.svc.validateEvaluationRelations(ctx, nil, attempt, concept, conceptVersion, qv)
	if err != nil {
		return err
	}
	settings, err := w.svc.vaultRepo.GetSettings(ctx, attempt.VaultID)
	if err != nil || settings == nil {
		return fmt.Errorf("vault settings not found: %s", attempt.VaultID)
	}

	ctx, err = w.svc.invocation(ctx, attempt.VaultID, "evaluate:"+attempt.ID)
	if err != nil {
		return err
	}
	taskRubrics, domainRubrics, err := prepareDomainRubrics(qv)
	if err != nil {
		return err
	}

	transcript := ""
	if attempt.Transcript != nil {
		transcript = *attempt.Transcript
	}

	speechMS := 1000
	if attempt.SpeechMeta != nil && *attempt.SpeechMeta != "" {
		var sm struct {
			SpeechMS int `json:"speech_ms"`
		}
		if err := json.Unmarshal([]byte(*attempt.SpeechMeta), &sm); err == nil {
			speechMS = sm.SpeechMS
		}
	} else if transcript == "" {
		speechMS = 0
	}

	var judgeResp *tasks.JudgeResponse
	modelName := w.svc.modelFor(ctx)
	if modelName == "" {
		modelName = "gemini-2.5-flash"
	}

	words := strings.Fields(transcript)
	if speechMS < 400 || len(words) < 3 || transcript == "" {
		domainPointsMiss := make([]tasks.PointVerdict, len(taskRubrics))
		for i, r := range taskRubrics {
			domainPointsMiss[i] = tasks.PointVerdict{ID: r.ID, Verdict: "miss"}
		}
		judgeResp = &tasks.JudgeResponse{
			Points:          domainPointsMiss,
			JudgeConfidence: 1.0,
			FeedbackSpoken:  "No answer detected.",
			NoAnswer:        true,
		}
	} else {
		judgeInput := tasks.JudgeInput{
			PromptText:     qv.PromptText,
			ExpectedAnswer: qv.ExpectedAnswer,
			Rubric:         taskRubrics,
			SourceExcerpts: map[string]string{concept.Key: conceptVersion.Statement},
			Transcript:     transcript,
			KeyTermHints:   []string{},
		}

		var err error
		judgeResp, err = tasks.JudgeAnswer(ctx, w.svc.llmProvider, modelName, judgeInput)
		if err != nil {
			return fmt.Errorf("llm judge failed: %w", err)
		}
	}

	if judgeResp.Model != "" {
		modelName = judgeResp.Model
	}
	judgeOutput := mapJudgeOutput(judgeResp)

	conf := model.ConfidenceUnsure
	cr, err := w.svc.attemptRepo.GetConfidenceRecord(ctx, attempt.ID)
	if err != nil {
		return err
	}
	if cr != nil && cr.Value >= 1 && cr.Value <= 3 {
		conf = model.Confidence(cr.Value)
	}

	policyCfg := evaluation.DefaultPolicyConfig()
	evalRes := evaluation.Apply(domainRubrics, judgeOutput, transcript, speechMS, conf, policyCfg)

	if err := w.commitEvaluation(ctx, attempt, concept, conceptVersion, qv, card, settings, evalRes, modelName); err != nil {
		return err
	}

	if w.svc.broadcaster != nil {
		w.svc.broadcaster.Broadcast(attempt.ID)
	}
	return nil
}

func (w *EvaluationWorker) commitEvaluation(
	ctx context.Context,
	attempt *practice.Attempt,
	concept *cognitive.Concept,
	conceptVersion *cognitive.ConceptVersion,
	qv *curriculum.QuestionVersion,
	card *knowledge.Card,
	settings *knowledge.VaultSettings,
	evalRes evaluation.EvaluationResult,
	modelName string,
) error {
	if w.svc.vaultLock != nil {
		unlock := w.svc.vaultLock.Lock(attempt.VaultID)
		defer unlock()
	}

	now := w.svc.clock.Now()
	nowMS := now.UnixMilli()

	evalID := w.svc.idGen.NewID()
	pointsJSON, _ := json.Marshal(evalRes.Points)
	misconTagsJSON, _ := json.Marshal(evalRes.MisconductTags)

	evalRecord := &practice.Evaluation{
		ID:                evalID,
		AttemptID:         attempt.ID,
		Version:           1,
		IsCurrent:         true,
		Overall:           string(evalRes.Overall),
		Coverage:          evalRes.Coverage,
		Rating:            int(evalRes.Rating),
		RatingSource:      string(evalRes.RatingSource),
		ContradictionKind: string(evalRes.ContradictionKind),
		MisconceptionTags: string(misconTagsJSON),
		Explanation:       evalRes.FeedbackSpoken,
		FeedbackSpoken:    &evalRes.FeedbackSpoken,
		Detail:            string(pointsJSON),
		NeedsReview:       evalRes.NeedsReview,
		NeedsReviewReason: &evalRes.NeedsReviewReason,
		Model:             &modelName,
		PromptVersion:     strPtr("v1"),
		CreatedAt:         nowMS,
	}

	err := w.svc.evalRepo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		if err := db.LockVault(ctx, tx, attempt.VaultID); err != nil {
			return err
		}
		if err := jobs.CheckLease(ctx, system.NewJobRepo(w.svc.evalRepo.DB()).WithTx(tx)); err != nil {
			return err
		}
		txEval := w.svc.evalRepo.WithTx(tx)
		txReview := w.svc.reviewLogRepo.WithTx(tx)
		txConcept := w.svc.conceptRepo.WithTx(tx)
		txAttempt := w.svc.attemptRepo.WithTx(tx)
		current, err := txAttempt.GetAttemptByID(ctx, attempt.ID)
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
		previous, err := txEval.GetCurrentEvaluationByAttemptID(ctx, attempt.ID)
		if err != nil {
			return err
		}
		if previous != nil {
			return txAttempt.UpdateAttemptState(ctx, attempt.ID, string(model.PipeEvaluated), nil)
		}
		currentConcept, err := txConcept.GetConceptByID(ctx, concept.ID)
		if err != nil {
			return err
		}
		if currentConcept == nil || currentConcept.CurrentVersionID != conceptVersion.ID {
			return fmt.Errorf("concept changed during evaluation")
		}
		currentCard, err := w.svc.validateEvaluationRelations(ctx, tx, current, currentConcept, conceptVersion, qv)
		if err != nil {
			return err
		}
		if !sameRevision(currentCard.CurrentRevisionID, card.CurrentRevisionID) {
			return fmt.Errorf("note changed during evaluation")
		}
		settings, err = w.svc.vaultRepo.WithTx(tx).GetSettings(ctx, attempt.VaultID)
		if err != nil {
			return err
		}
		if settings == nil {
			return fmt.Errorf("vault settings disappeared")
		}
		sched, err := txConcept.GetSchedule(ctx, concept.ID)
		if err != nil {
			return err
		}
		if sched == nil {
			sched = &cognitive.ConceptSchedule{
				ConceptID: concept.ID,
				State:     string(model.StateNew),
			}
		}

		fsrsSched := buildFSRSScheduler(settings)
		cardBefore := fsrs.Card{
			Stability:  sched.Stability,
			Difficulty: sched.Difficulty,
			State:      fsrs.State(sched.State),
			Reps:       sched.Reps,
			Lapses:     sched.Lapses,
		}
		if sched.LastReviewedAt != nil {
			cardBefore.LastReview = time.UnixMilli(*sched.LastReviewedAt).UTC()
		}

		seed := hashSeed(attempt.ID, concept.ID)
		nextCard, info := fsrsSched.Next(cardBefore, fsrs.Rating(evalRes.Rating), now, seed)

		reviewLogID := w.svc.idGen.NewID()
		reviewLog := &practice.ReviewLog{
			ID:               reviewLogID,
			ConceptID:        concept.ID,
			AttemptID:        &attempt.ID,
			Rating:           int(evalRes.Rating),
			Source:           string(model.ReviewAttempt),
			ReviewedAt:       nowMS,
			ElapsedDays:      info.Elapsed,
			StateBefore:      string(cardBefore.State),
			StabilityBefore:  info.SBefore,
			DifficultyBefore: info.DBefore,
			Retrievability:   &info.R,
			StabilityAfter:   info.SAfter,
			DifficultyAfter:  info.DAfter,
			IntervalDays:     info.Interval,
			ParamsVersion:    settings.FsrsVersion,
		}

		cResultID := w.svc.idGen.NewID()
		cResult := &practice.ConceptResult{
			ID:                cResultID,
			EvaluationID:      evalID,
			AttemptID:         attempt.ID,
			ConceptID:         concept.ID,
			ConceptVersionID:  conceptVersion.ID,
			Overall:           string(evalRes.Overall),
			Coverage:          evalRes.Coverage,
			Rating:            int(evalRes.Rating),
			PointsHit:         "[]",
			PointsMissed:      "[]",
			ContradictionKind: string(evalRes.ContradictionKind),
			ReviewLogID:       &reviewLogID,
		}

		schedUpdate := computeScheduleUpdate(sched, nextCard, info, evalRes, now, nowMS)

		if err := txEval.InsertEvaluation(ctx, evalRecord); err != nil {
			return fmt.Errorf("inserting evaluation: %w", err)
		}
		if err := txReview.InsertReviewLog(ctx, reviewLog); err != nil {
			return fmt.Errorf("inserting review log: %w", err)
		}
		if err := txEval.InsertConceptResult(ctx, cResult); err != nil {
			return fmt.Errorf("inserting concept result: %w", err)
		}
		if err := txConcept.UpsertSchedule(ctx, schedUpdate); err != nil {
			return fmt.Errorf("updating concept schedule: %w", err)
		}
		if _, err := txConcept.RecomputeKnowledgeState(ctx, attempt.CardID, nowMS); err != nil {
			return fmt.Errorf("recomputing card knowledge state: %w", err)
		}
		if err := txAttempt.UpdateAttemptState(ctx, attempt.ID, string(model.PipeEvaluated), nil); err != nil {
			return fmt.Errorf("updating attempt state: %w", err)
		}
		if w.svc.jobQueue != nil {
			if err := w.svc.jobQueue.EnqueueTx(ctx, w.svc.jobQueue.Repo.WithTx(tx), "generate_questions", model.JobPriorityBackground, map[string]string{"concept_id": concept.ID}, "genq:"+concept.ID+":"+attempt.ID, 0); err != nil {
				return err
			}
		}
		return markDomainCommitted(ctx, system.NewJobRepo(w.svc.evalRepo.DB()).WithTx(tx))
	})
	if err != nil {
		return err
	}
	if w.svc.jobQueue != nil {
		w.svc.jobQueue.Notify()
	}

	return nil
}

func prepareDomainRubrics(qv *curriculum.QuestionVersion) ([]tasks.RubricPoint, []evaluation.RubricPoint, error) {
	var taskRubrics []tasks.RubricPoint
	if err := json.Unmarshal([]byte(qv.Rubric), &taskRubrics); err != nil {
		return nil, nil, fmt.Errorf("invalid question rubric: %w", err)
	}
	return taskRubrics, tasks.ToDomainRubrics(taskRubrics), nil
}

func mapJudgeOutput(judgeResp *tasks.JudgeResponse) evaluation.JudgeOutput {
	if judgeResp == nil {
		return evaluation.JudgeOutput{}
	}
	return tasks.ToDomainJudge(judgeResp)
}

func buildFSRSScheduler(settings *knowledge.VaultSettings) *fsrs.Scheduler {
	params := fsrs.DefaultFSRS6()
	if settings.FsrsVersion == "fsrs5" {
		params = fsrs.DefaultFSRS5()
	}
	return &fsrs.Scheduler{
		P:                params,
		DesiredRetention: settings.DesiredRetention,
		MaxIntervalDays:  float64(settings.MaxIntervalDays),
		RelearnDelay:     time.Duration(settings.RelearnDelayMin) * time.Minute,
		Fuzz:             false,
	}
}

func hashSeed(attemptID, conceptID string) uint64 {
	h := sha256.Sum256([]byte(attemptID + ":" + conceptID))
	return binary.BigEndian.Uint64(h[:8])
}

func computeScheduleUpdate(
	sched *cognitive.ConceptSchedule,
	nextCard fsrs.Card,
	info fsrs.Info,
	evalRes evaluation.EvaluationResult,
	now time.Time,
	nowMS int64,
) *cognitive.ConceptSchedule {
	activeMiscon := sched.ActiveMisconception
	clearStreak := sched.MisconceptionClearStreak

	hasMiscon := evalRes.ContradictionKind != model.ContradictionNone
	for _, tag := range evalRes.MisconductTags {
		if tag == "overconfident_error" {
			hasMiscon = true
			break
		}
	}

	if evalRes.Overall == model.OverallCorrect {
		clearStreak++
		if clearStreak >= 2 {
			activeMiscon = false
			clearStreak = 0
		}
	} else {
		clearStreak = 0
		if hasMiscon {
			activeMiscon = true
		}
	}

	dueAtMS := now.Add(time.Duration(info.Interval*24) * time.Hour).UnixMilli()
	return &cognitive.ConceptSchedule{
		ConceptID:                sched.ConceptID,
		Stability:                nextCard.Stability,
		Difficulty:               nextCard.Difficulty,
		DueAt:                    dueAtMS,
		LastReviewedAt:           &nowMS,
		Reps:                     nextCard.Reps,
		Lapses:                   nextCard.Lapses,
		State:                    string(nextCard.State),
		ActiveMisconception:      activeMiscon,
		MisconceptionClearStreak: clearStreak,
		UpdatedAt:                nowMS,
	}
}
