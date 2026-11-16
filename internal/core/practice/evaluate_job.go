package practice

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/domain/evaluation"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
)

// HandleEvaluateAttempt evaluates answer transcripts using LLM Judge, applies grading policy,
// updates FSRS concept memory stability, and broadcasts updates to long-polling clients.
func (worker *Workers) HandleEvaluateAttempt(ctx context.Context, payload []byte) error {
	var req struct {
		AttemptID string `json:"attempt_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("unmarshaling evaluate_attempt payload: %w", err)
	}

	if committed, err := jobs.DomainCommitted(ctx, worker.store.Jobs()); err != nil {
		return err
	} else if committed {
		return nil
	}

	attempt, err := worker.store.Attempts().GetAttemptByID(ctx, req.AttemptID)
	if err != nil || attempt == nil {
		return fmt.Errorf("attempt not found: %s", req.AttemptID)
	}

	if attempt.PipelineState == string(model.PipeEvaluated) {
		return nil
	}

	questionVersion, err := worker.store.Questions().GetQuestionVersionByID(ctx, attempt.QuestionVersionID)
	if err != nil || questionVersion == nil {
		return fmt.Errorf("question version not found: %s", attempt.QuestionVersionID)
	}

	concept, err := worker.store.Concepts().GetConceptByID(ctx, attempt.ConceptID)
	if err != nil || concept == nil {
		return fmt.Errorf("concept not found: %s", attempt.ConceptID)
	}

	conceptVersion, err := worker.store.Concepts().GetLatestConceptVersion(ctx, attempt.ConceptID)
	if err != nil || conceptVersion == nil {
		return fmt.Errorf("concept version not found: %s", attempt.ConceptID)
	}

	note, err := validateEvaluationRelations(ctx, worker.store, attempt, concept, conceptVersion, questionVersion)
	if err != nil {
		return err
	}
	settings, err := worker.store.Vaults().GetSettings(ctx, attempt.VaultID)
	if err != nil || settings == nil {
		return fmt.Errorf("vault settings not found: %s", attempt.VaultID)
	}

	ctx, err = llm.WithTaskContext(ctx, worker.store.Vaults(), attempt.VaultID, "evaluate:"+attempt.ID)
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

	var judgeResp *learning.JudgeResponse

	words := strings.Fields(transcript)
	if speechMS < 400 || len(words) < 3 || transcript == "" {
		domainPointsMiss := make([]learning.PointVerdict, len(taskRubrics))
		for i, r := range taskRubrics {
			domainPointsMiss[i] = learning.PointVerdict{ID: r.ID, Verdict: "miss"}
		}
		judgeResp = &learning.JudgeResponse{
			Points:          domainPointsMiss,
			JudgeConfidence: 1.0,
			FeedbackSpoken:  "No answer detected.",
			NoAnswer:        true,
		}
	} else {
		judgeInput := learning.JudgeInput{
			QuestionText:   questionVersion.QuestionText,
			ExpectedAnswer: questionVersion.ExpectedAnswer,
			Rubric:         taskRubrics,
			SourceExcerpts: map[string]string{concept.Key: conceptVersion.Statement},
			Transcript:     transcript,
			KeyTermHints:   []string{},
		}

		var err error
		judgeResp, err = worker.llmProvider.JudgeAttempt(ctx, judgeInput)
		if err != nil {
			return fmt.Errorf("llm judge failed: %w", err)
		}
	}

	modelName := judgeResp.Model
	judgeOutput := mapJudgeOutput(judgeResp)

	confidence := model.ConfidenceUnsure
	confidenceRecord, err := worker.store.Attempts().GetConfidenceRecord(ctx, attempt.ID)
	if err != nil {
		return err
	}
	if confidenceRecord != nil && confidenceRecord.Value >= 1 && confidenceRecord.Value <= 3 {
		confidence = model.Confidence(confidenceRecord.Value)
	}

	policyCfg := evaluation.DefaultPolicyConfig()
	evaluationResult := evaluation.Apply(domainRubrics, judgeOutput, transcript, speechMS, confidence, policyCfg)

	if err := worker.commitEvaluation(ctx, attempt, concept, conceptVersion, questionVersion, note, settings, evaluationResult, modelName, judgeResp.Generation); err != nil {
		return err
	}

	return nil
}
