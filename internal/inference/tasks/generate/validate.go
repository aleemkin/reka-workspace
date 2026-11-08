package generate

import (
	"fmt"
	"strings"
	"unicode"

	taskmodels "github.com/aleemkin/reka/internal/contracts/learning"
)

// Validate verifies pedagogical constraints for spoken practice questions:
//   - Prompt length: <= 45 words, speakable without URLs or "according to" references.
//   - Leakage prevention: reject a full answer copied into the question.
//     Mentioning the subject's name alone does not establish answer leakage.
//   - Expected answer: <= 120 words.
//   - Rubric: 2-5 points, weights 1-3, at least 1 mandatory point.
func Validate(response *taskmodels.QuestionResponse, allowedKeys map[string]bool, primaryKey string) []string {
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

	// The learner cannot see the source. Narrow phrases avoid rejecting legitimate
	// subjects such as "the source code" or "the textbook".
	spokenQuestion := " " + spokenWords(response.QuestionText) + " "
	for _, phrase := range unseenSourcePhrases {
		if strings.Contains(spokenQuestion, " "+phrase+" ") {
			errs = append(errs, fmt.Sprintf("question_text refers to source material the learner cannot see (%q)", phrase))
			break
		}
	}

	ansWords := len(strings.Fields(response.ExpectedAnswer))
	if ansWords == 0 {
		errs = append(errs, "expected_answer is empty")
	}
	// Semantic leakage is addressed in the prompt and quality evaluation. A term
	// like "Magna Carta" can be necessary context without revealing an answer.
	answer := spokenWords(response.ExpectedAnswer)
	question := spokenWords(response.QuestionText)
	if answer != "" && strings.Contains(" "+question+" ", " "+answer+" ") {
		errs = append(errs, "question_text contains the complete expected answer")
	}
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
		if strings.TrimSpace(p.Text) == "" {
			errs = append(errs, fmt.Sprintf("rubric point %d text is empty", i+1))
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

var unseenSourcePhrases = []string{
	"in the text", "the text say", "the text says", "the text state", "the text states",
	"the source say", "the source says", "the source state", "the source states",
	"in the source", "the passage", "provided data", "the provided", "the given text", "the statement says",
}

// Compare complete answers on word boundaries, tolerating spoken punctuation.
func spokenWords(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}
