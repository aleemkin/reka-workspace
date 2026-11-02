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
func Validate(response *taskmodels.QuestionResponse, allowedKeys map[string]bool, keyTerms []taskmodels.KeyTerm, primaryKey string) []string {
	var errs []string

	questionWords := len(strings.Fields(response.QuestionText))
	if questionWords > 45 {
		errs = append(errs, fmt.Sprintf("question_text too long (%d words > 45)", questionWords))
	}
	if questionWords == 0 {
		errs = append(errs, "question_text is empty")
	}

	lowerQuestion := strings.ToLower(response.QuestionText)
	if strings.Contains(lowerQuestion, "http://") || strings.Contains(lowerQuestion, "https://") ||
		strings.Contains(lowerQuestion, "according to") || strings.Contains(lowerQuestion, "in the note") ||
		strings.Contains(lowerQuestion, "code block") || strings.Contains(lowerQuestion, "this concept") {
		errs = append(errs, "question_text contains forbidden deictic references ('according to', 'in the note', 'code block', etc.)")
	}

	termHits := 0
	for _, kt := range keyTerms {
		if kt.Term != "" && strings.Contains(lowerQuestion, strings.ToLower(kt.Term)) {
			termHits++
		}
	}
	if len(keyTerms) > 0 && float64(termHits)/float64(len(keyTerms)) > 0.50 {
		errs = append(errs, "question_text leaks answer: > 50% of key terms appear in prompt")
	}

	ansWords := len(strings.Fields(response.ExpectedAnswer))
	if ansWords > 120 {
		errs = append(errs, fmt.Sprintf("expected_answer too long (%d words > 120)", ansWords))
	}

	if len(response.Rubric) < 2 || len(response.Rubric) > 5 {
		errs = append(errs, fmt.Sprintf("rubric must contain 2-5 points (got %d)", len(response.Rubric)))
	}

	hasRequired := false
	for i, p := range response.Rubric {
		if response.Rubric[i].ID == "" {
			response.Rubric[i].ID = fmt.Sprintf("r%d", i+1)
		}
		if response.Rubric[i].Text == "" {
			if p.Criterion != "" {
				response.Rubric[i].Text = p.Criterion
			} else if p.Description != "" {
				response.Rubric[i].Text = p.Description
			}
		}
		if p.Required {
			hasRequired = true
		}
		if p.Weight < 1 {
			response.Rubric[i].Weight = 1
		} else if p.Weight > 3 {
			response.Rubric[i].Weight = 3
		}
		if !allowedKeys[p.ConceptKey] {
			response.Rubric[i].ConceptKey = primaryKey
		}
	}
	if !hasRequired && len(response.Rubric) > 0 {
		response.Rubric[0].Required = true
	}

	return errs
}
