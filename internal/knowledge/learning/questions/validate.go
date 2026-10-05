package questions

import (
	"fmt"
	"strings"
	"unicode"

	taskmodels "github.com/aleemkin/reka/internal/knowledge/learning/content"
)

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
	if strings.Contains(lowerQuestion, "http://") || strings.Contains(lowerQuestion, "https://") {
		errs = append(errs, "question_text must not contain URLs")
	}

	ansWords := len(strings.Fields(response.ExpectedAnswer))
	if ansWords == 0 {
		errs = append(errs, "expected_answer is empty")
	}
	answer := spokenWords(response.ExpectedAnswer)
	spokenQuestion := spokenWords(response.QuestionText)
	if answer != "" && strings.Contains(" "+spokenQuestion+" ", " "+answer+" ") {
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

func spokenWords(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}
