// Package judge implements structured prompt construction and validation for answer evaluation tasks.
package judge

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

// SystemPrompt guides grading of spoken transcript against rubric points.
const SystemPrompt = `You are an expert, rigorous technical examiner and software systems evaluator.
Evaluate a developer's spoken answer against a formal technical rubric.
1. Technical Homophone & ASR Tolerance:
   Input is from Whisper ASR. Forgive phonetic slips when intent is clear:
   - "goroutine" ("go routine", "go teen", "gopher")
   - "epoll" ("e-poll", "apple", "a poll")
   - "mutex" ("mute x", "mutax"), "malloc" ("my lock", "ma-lock")
   - "gRPC" ("g r p c", "gee r p c"), "k8s" ("k eight s", "kates")
   - "OAuth" ("o-auth", "all off"), "sync.Pool" ("sync pool", "sink pool")
   - "B-tree" ("be tree", "b tree"), "idempotency" ("eye dem potency")
   Ignore filler words ("um", "uh", "you know"). Reward conceptual paraphrasing.
2. High-Discrimination Technical Accuracy (Zero-Tolerance for False Equivalence):
   DO NOT forgive conflation of distinct computer science principles:
   - Concurrency != Parallelism, Mutex != Semaphore, AuthN != AuthZ
   - Process != Thread/Goroutine, Non-blocking I/O != Asynchronous I/O
   - Pessimistic locking != Optimistic concurrency, Strong != Eventual consistency
   If falsely conflated, assign verdict="miss" and report a contradiction.
3. Evaluation & Output:
   - For each point: verdict ("hit", "partial", "miss"), transcript evidence quote, and note.
   - If learner gave up, said nothing, or "I don't know", set no_answer=true.
   - Spoken feedback: <= 40 words, dense, actionable, second-person ("You correctly identified X, but missed Y."). No fluffy cheerleading.
Output strictly in this JSON schema:
{
  "points": [
    {"id": "<rubric_id>", "verdict": "hit|partial|miss", "evidence": "<quote from answer>", "note": "<optional>"}
  ],
  "contradictions": [
    {"kind": "source|self", "rubric_id": "<id>", "quote": "<quote>", "explanation": "<why false>"}
  ],
  "feedback_spoken": "You ...",
  "no_answer": false
}`

// Run evaluates a learner's spoken response transcript against formal rubric points.
func Run(
	ctx context.Context,
	provider llm.LLMProvider,
	modelName string,
	input taskmodels.JudgeInput,
) (*taskmodels.JudgeResponse, error) {
	var rubricBuf strings.Builder
	for _, p := range input.Rubric {
		rubricBuf.WriteString(fmt.Sprintf("- ID: %s | Required: %v | Weight: %d | Concept: %s\n  Criterion: %s\n",
			p.ID, p.Required, p.Weight, p.ConceptKey, p.Text))
	}

	var sourceBuf strings.Builder
	keys := make([]string, 0, len(input.SourceExcerpts))
	for key := range input.SourceExcerpts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		sourceBuf.WriteString(fmt.Sprintf("[%s]: %s\n", key, input.SourceExcerpts[key]))
	}

	userPrompt := fmt.Sprintf(`Question: %s
Expected Answer: %s

Rubric:
%s
Source Excerpts:
%s
Key Term Hints Detected in Speech: %s

<answer>
%s
</answer>`, input.QuestionText, input.ExpectedAnswer, rubricBuf.String(), sourceBuf.String(),
		strings.Join(input.KeyTermHints, ", "), input.Transcript)

	expectedPointIDs := make(map[string]bool)
	for _, p := range input.Rubric {
		expectedPointIDs[p.ID] = true
	}

	maxAttempts := 3
	currentPrompt := userPrompt

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req := llm.JSONRequest{
			CallIndex:   attempt,
			Model:       modelName,
			System:      SystemPrompt,
			User:        currentPrompt,
			Temperature: 0.0,
			Purpose:     "evaluate_attempt",
		}

		raw, usage, err := provider.GenerateJSON(ctx, llm.ApplyInvocation(ctx, req))
		if err != nil {
			return nil, fmt.Errorf("llm generation failed: %w", err)
		}

		var resp taskmodels.JudgeResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			if attempt < maxAttempts {
				currentPrompt = fmt.Sprintf("%s\n\nJSON syntax error: %v. Please return strictly valid JSON.", userPrompt, err)
				continue
			}
			return nil, fmt.Errorf("decoding judge response: %w", err)
		}

		if len(resp.Points) == 0 && len(resp.Evaluations) > 0 {
			resp.Points = resp.Evaluations
		}
		if resp.FeedbackSpoken == "" && resp.SpokenFeedback != "" {
			resp.FeedbackSpoken = resp.SpokenFeedback
		}

		valErrors := Validate(&resp, expectedPointIDs)
		if len(valErrors) == 0 {
			resp.Model = usage.Model
			return &resp, nil
		}

		if attempt < maxAttempts {
			currentPrompt = fmt.Sprintf("%s\n\nPrevious response had validation errors:\n- %s\nPlease repair and output valid JSON.",
				userPrompt, strings.Join(valErrors, "\n- "))
			continue
		}

		return nil, fmt.Errorf("judge validation failed after %d attempts: %s", maxAttempts, strings.Join(valErrors, "; "))
	}

	return nil, fmt.Errorf("judge evaluation failed")
}
