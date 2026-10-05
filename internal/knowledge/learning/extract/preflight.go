package extract

import "github.com/aleemkin/reka/internal/knowledge/learning/content"

// VisitPreflightPrompts visits the extraction prompt and, for long notes, the outline prompt.
func VisitPreflightPrompts(title, text string, refs []content.ExistingConceptRef, countTokens func(string) (int, error), visit func(string, string) error) (int, error) {
	instructions, input := Prompt(title, text, refs)
	tokens, err := countTokens(text)
	if err != nil {
		return 0, err
	}
	if err := visit(instructions, input); err != nil {
		return tokens, err
	}
	if tokens > OutlineThreshold {
		instructions, input = OutlinePrompt(title, text, countTokens)
		return tokens, visit(instructions, input)
	}
	return tokens, nil
}
