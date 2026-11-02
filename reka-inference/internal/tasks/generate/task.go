// Package generate implements structured prompt construction and validation for question generation tasks.
package generate

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

// SystemPrompt enforces 17 cognitive angles, auditory conciseness, anti-leakage, and applied learning.
const SystemPrompt = `You are an expert systems engineering examiner creating spoken retrieval practice questions.
Goal: Formulate a single, completely self-contained technical question designed for oral active recall practice that challenges the engineer across one of 17 cognitive angles.

Core Requirements:
1. 100% Complete & Self-Contained (Blind Auditory Rule):
   - The user is speaking aloud without looking at their notes or screen.
   - BANNED: "in the note", "according to the note", "look at the code snippet", "explain this concept".
   - The question text MUST provide all necessary technical context, scenario parameters, or system constraints in the question itself.
2. Cognitive Angles (qtype):
   - Understand: recall (facts/syntax), mechanism (internal execution), explain (teach to junior dev), trace (step-by-step lifecycle).
   - Apply: apply (novel scenario), design (architectural requirement), predict (runtime behavior/output).
   - Challenge: troubleshoot (diagnose symptom/root cause), edge_case (empty/huge/concurrent bounds), defend (justify choices), critique (find weak points), misconception (correct subtle falsehoods).
   - Connect: compare (contrast related tools), tradeoff (pros/cons of A vs B), when_not_to_use (anti-patterns), link (relation to other systems), change_constraint (scale/cost shifts), interview (technical interview question).
3. Brevity & Spoken Delivery: Question text must be <= 45 words, punchy, spoken-friendly, with no markdown code blocks or backticks.
4. Anti-Leakage: Question MUST NOT leak the answer or mechanism.
5. Rubric Design (2-5 points):
   - Points test causal reasoning, root cause accuracy, trade-off depth, or edge-case handling.
   - Point weights in [1, 3], with at least 1 mandatory point (required=true).
6. Beyond-the-Notes Applied Learning:
   - You are NOT restricted to only the literal words, facts, or narrow scope of the source note.
   - You are explicitly encouraged to craft questions with realistic engineering scenarios, edge cases, failure modes, or real-world systems constraints that may extend beyond the note.
   - True active learning tests how the concept behaves in practical situations, not rote repetition of note text.
Return a JSON object with these fields:
- qtype: the selected cognitive angle.
- question_text: the spoken retrieval question.
- expected_answer: the correct answer.
- rubric: an array of {id, text, weight, required, concept_key} scoring points.
- est_answer_seconds: estimated time to answer as an integer.
Output only the JSON object.`

// Run produces a targeted spoken retrieval practice question with a grading rubric.
func Run(
	ctx context.Context,
	provider llm.LLMProvider,
	modelName string,
	qtype string,
	primary taskmodels.ConceptContext,
	related []taskmodels.ConceptContext,
) (*taskmodels.QuestionResponse, error) {
	var conceptsBuf strings.Builder
	conceptsBuf.WriteString(fmt.Sprintf("Primary Concept [%s]: %s\nStatement: %s\n", primary.Key, primary.Title, primary.Statement))
	for _, rel := range related {
		conceptsBuf.WriteString(fmt.Sprintf("Related Concept [%s]: %s\nStatement: %s\n", rel.Key, rel.Title, rel.Statement))
	}

	angleInstruction := "Question Type: Select the most effective cognitive angle (e.g. scenario, edge_case, explain, troubleshoot, tradeoff, or compare) to test true applied understanding."
	if qtype != "" && qtype != "auto" {
		angleInstruction = fmt.Sprintf("Question Type: %s", qtype)
	}

	userPrompt := fmt.Sprintf(`%s

Concepts:
%s`, angleInstruction, conceptsBuf.String())

	allowedKeys := make(map[string]bool)
	allowedKeys[primary.Key] = true
	for _, rel := range related {
		allowedKeys[rel.Key] = true
	}

	maxAttempts := 3
	currentPrompt := userPrompt

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req := llm.JSONRequest{
			CallIndex:   attempt,
			Model:       modelName,
			System:      SystemPrompt,
			User:        currentPrompt,
			Temperature: 0.3,
			Purpose:     "generate_questions",
		}

		raw, usage, err := provider.GenerateJSON(ctx, llm.ApplyInvocation(ctx, req))
		if err != nil {
			return nil, fmt.Errorf("llm generation failed: %w", err)
		}

		var resp taskmodels.QuestionResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			if attempt < maxAttempts {
				currentPrompt = fmt.Sprintf("%s\n\nJSON syntax error: %v. Please return strictly valid JSON.", userPrompt, err)
				continue
			}
			return nil, fmt.Errorf("decoding question response: %w", err)
		}
		if resp.QType == "" {
			if qtype != "" && qtype != "auto" {
				resp.QType = qtype
			} else {
				resp.QType = "explain"
			}
		}

		valErrors := Validate(&resp, allowedKeys, primary.KeyTerms, primary.Key)
		if len(valErrors) == 0 {
			resp.Model = usage.Model
			return &resp, nil
		}

		if attempt < maxAttempts {
			currentPrompt = fmt.Sprintf("%s\n\nPrevious response had validation errors:\n- %s\nPlease repair and output valid JSON.",
				userPrompt, strings.Join(valErrors, "\n- "))
			continue
		}

		return nil, fmt.Errorf("question validation failed after %d attempts: %s", maxAttempts, strings.Join(valErrors, "; "))
	}

	return nil, fmt.Errorf("question generation failed")
}
