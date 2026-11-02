package generate

import (
	"fmt"
	"strings"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
)

// Validate verifies pedagogical constraints for spoken practice questions:
//   - Prompt length: <= 45 words, speakable without URLs or "according to" references.
//   - Leakage prevention: at most 50% of expected answer key terms appear in prompt.
//   - Expected answer: <= 120 words.
//   - Rubric: 2-5 points, weights 1-3, at least 1 mandatory point.
func Validate(resp *taskmodels.QuestionResponse, allowedKeys map[string]bool, keyTerms []taskmodels.KeyTerm, primaryKey string) []string {
	var errs []string

	promptWords := len(strings.Fields(resp.PromptText))
	if promptWords > 45 {
		errs = append(errs, fmt.Sprintf("prompt_text too long (%d words > 45)", promptWords))
	}
	if promptWords == 0 {
		errs = append(errs, "prompt_text is empty")
	}

	lowerPrompt := strings.ToLower(resp.PromptText)
	if strings.Contains(lowerPrompt, "http://") || strings.Contains(lowerPrompt, "https://") ||
		strings.Contains(lowerPrompt, "according to") || strings.Contains(lowerPrompt, "in the note") ||
		strings.Contains(lowerPrompt, "code block") || strings.Contains(lowerPrompt, "this concept") {
		errs = append(errs, "prompt_text contains forbidden deictic references ('according to', 'in the note', 'code block', etc.)")
	}

	termHits := 0
	for _, kt := range keyTerms {
		if kt.Term != "" && strings.Contains(lowerPrompt, strings.ToLower(kt.Term)) {
			termHits++
		}
	}
	if len(keyTerms) > 0 && float64(termHits)/float64(len(keyTerms)) > 0.50 {
		errs = append(errs, "prompt_text leaks answer: > 50% of key terms appear in prompt")
	}

	ansWords := len(strings.Fields(resp.ExpectedAnswer))
	if ansWords > 120 {
		errs = append(errs, fmt.Sprintf("expected_answer too long (%d words > 120)", ansWords))
	}

	if len(resp.Rubric) < 2 || len(resp.Rubric) > 5 {
		errs = append(errs, fmt.Sprintf("rubric must contain 2-5 points (got %d)", len(resp.Rubric)))
	}

	hasRequired := false
	for i, p := range resp.Rubric {
		if resp.Rubric[i].ID == "" {
			resp.Rubric[i].ID = fmt.Sprintf("r%d", i+1)
		}
		if resp.Rubric[i].Text == "" {
			if p.Criterion != "" {
				resp.Rubric[i].Text = p.Criterion
			} else if p.Description != "" {
				resp.Rubric[i].Text = p.Description
			}
		}
		if p.Required {
			hasRequired = true
		}
		if p.Weight < 1 {
			resp.Rubric[i].Weight = 1
		} else if p.Weight > 3 {
			resp.Rubric[i].Weight = 3
		}
		if !allowedKeys[p.ConceptKey] {
			resp.Rubric[i].ConceptKey = primaryKey
		}
	}
	if !hasRequired && len(resp.Rubric) > 0 {
		resp.Rubric[0].Required = true
	}

	return errs
}
