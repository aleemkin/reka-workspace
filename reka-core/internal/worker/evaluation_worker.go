package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aleemkin/reka-core/internal/domain/evaluation"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/llm/tasks"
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
func (worker *EvaluationWorker) Handle(ctx context.Context, payload []byte) error {
	return worker.HandleEvaluateAttempt(ctx, payload)
}

// HandleEvaluateAttempt evaluates answer transcripts using LLM Judge, applies grading policy,
// updates FSRS concept memory stability, and broadcasts updates to long-polling clients.
func (worker *EvaluationWorker) HandleEvaluateAttempt(ctx context.Context, payload []byte) error {
	var req struct {
		AttemptID string `json:"attempt_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling evaluate_attempt payload: %w", err)
	}

	if committed, err := worker.svc.domainCommitted(ctx); err != nil {
		return err
	} else if committed {
		return nil
	}

	attempt, err := worker.svc.attemptRepo.GetAttemptByID(ctx, req.AttemptID)
	if err != nil || attempt == nil {
		return fmt.Errorf("attempt not found: %s", req.AttemptID)
	}

	if attempt.PipelineState == string(model.PipeEvaluated) {
		return nil
	}

	questionVersion, err := worker.svc.questionRepo.GetQuestionVersionByID(ctx, attempt.QuestionVersionID)
	if err != nil || questionVersion == nil {
		return fmt.Errorf("question version not found: %s", attempt.QuestionVersionID)
	}

	concept, err := worker.svc.conceptRepo.GetConceptByID(ctx, attempt.ConceptID)
	if err != nil || concept == nil {
		return fmt.Errorf("concept not found: %s", attempt.ConceptID)
	}

	conceptVersion, err := worker.svc.conceptRepo.GetLatestConceptVersion(ctx, attempt.ConceptID)
	if err != nil || conceptVersion == nil {
		return fmt.Errorf("concept version not found: %s", attempt.ConceptID)
	}

	note, err := worker.svc.validateEvaluationRelations(ctx, nil, attempt, concept, conceptVersion, questionVersion)
	if err != nil {
		return err
	}
	settings, err := worker.svc.vaultRepo.GetSettings(ctx, attempt.VaultID)
	if err != nil || settings == nil {
		return fmt.Errorf("vault settings not found: %s", attempt.VaultID)
	}

	ctx, err = worker.svc.invocation(ctx, attempt.VaultID, "evaluate:"+attempt.ID)
	if err != nil {
		return err
	}
	taskRubrics, domainRubrics, err := prepareDomainRubrics(questionVersion)
	if err != nil {
		return err
	}

	transcript := ""
	if attempt.Transcript != nil {
		transcript = *attempt.Transcript
	}

	speechMS := 1000
	if attempt.SpeechMeta != nil && *attempt.SpeechMeta != "" {
		var speechMetadata struct {
			SpeechMS int `json:"speech_ms"`
		}
		if err := json.Unmarshal([]byte(*attempt.SpeechMeta), &speechMetadata); err == nil {
			speechMS = speechMetadata.SpeechMS
		}
	} else if transcript == "" {
		speechMS = 0
	}

	var judgeResp *tasks.JudgeResponse
	modelName := worker.svc.modelFor(ctx)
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
			QuestionText:   questionVersion.QuestionText,
			ExpectedAnswer: questionVersion.ExpectedAnswer,
			Rubric:         taskRubrics,
			SourceExcerpts: map[string]string{concept.Key: conceptVersion.Statement},
			Transcript:     transcript,
			KeyTermHints:   []string{},
		}

		var err error
		judgeResp, err = tasks.JudgeAnswer(ctx, worker.svc.llmProvider, modelName, judgeInput)
		if err != nil {
			return fmt.Errorf("llm judge failed: %w", err)
		}
	}

	if judgeResp.Model != "" {
		modelName = judgeResp.Model
	}
	judgeOutput := mapJudgeOutput(judgeResp)

	confidence := model.ConfidenceUnsure
	confidenceRecord, err := worker.svc.attemptRepo.GetConfidenceRecord(ctx, attempt.ID)
	if err != nil {
		return err
	}
	if confidenceRecord != nil && confidenceRecord.Value >= 1 && confidenceRecord.Value <= 3 {
		confidence = model.Confidence(confidenceRecord.Value)
	}

	policyCfg := evaluation.DefaultPolicyConfig()
	evaluationResult := evaluation.Apply(domainRubrics, judgeOutput, transcript, speechMS, confidence, policyCfg)

	if err := worker.commitEvaluation(ctx, attempt, concept, conceptVersion, questionVersion, note, settings, evaluationResult, modelName); err != nil {
		return err
	}

	if worker.svc.broadcaster != nil {
		worker.svc.broadcaster.Broadcast(attempt.ID)
	}
	return nil
}
