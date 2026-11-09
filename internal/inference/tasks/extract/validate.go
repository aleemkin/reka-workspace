package extract

import (
	"fmt"
	"strings"

	"github.com/aleemkin/reka/internal/contracts/learning"
)

// Validate checks extraction invariants without silently rewriting model output.
// Anchors are optional context, not a condition for accepting a text extraction.
func Validate(response *learning.ExtractionResponse, _ string, existing []learning.ExistingConceptRef) []string {
	var errs []string
	skipped := response.SkippedReason != nil && strings.TrimSpace(*response.SkippedReason) != ""
	if len(response.Concepts) == 0 {
		if !skipped {
			errs = append(errs, "empty extraction requires a nonempty skipped_reason")
		}
		return errs
	}
	if response.SkippedReason != nil {
		errs = append(errs, "skipped_reason must be null when concepts are present")
	}
	existingKeys := make(map[string]bool, len(existing))
	for _, reference := range existing {
		existingKeys[reference.Key] = true
	}
	keys, matches := make(map[string]bool), make(map[string]bool)
	for i, concept := range response.Concepts {
		prefix := fmt.Sprintf("concept %d", i+1)
		if strings.TrimSpace(concept.Key) == "" || keys[concept.Key] {
			errs = append(errs, prefix+": key must be nonempty and unique")
		}
		keys[concept.Key] = true
		if strings.TrimSpace(concept.Title) == "" {
			errs = append(errs, prefix+": title is empty")
		}
		words := len(strings.Fields(concept.Statement))
		if words == 0 || words > 250 {
			errs = append(errs, prefix+": statement must contain 1-250 words")
		}
		statement := strings.ToLower(concept.Statement)
		for _, reference := range []string{"this note", "the above", "as mentioned"} {
			if strings.Contains(statement, reference) {
				errs = append(errs, prefix+": statement must stand alone")
				break
			}
		}
		switch concept.Kind {
		case "definition", "mechanism", "rule", "fact":
		default:
			errs = append(errs, prefix+": invalid kind")
		}
		switch concept.Importance {
		case "core", "supporting", "detail":
		default:
			errs = append(errs, prefix+": invalid importance")
		}
		if concept.MatchKey != nil {
			key := *concept.MatchKey
			if !existingKeys[key] || matches[key] {
				errs = append(errs, prefix+": match_key must name a supplied existing concept and be used once")
			}
			matches[key] = true
		}
		for _, term := range concept.KeyTerms {
			if strings.TrimSpace(term.Term) == "" {
				errs = append(errs, prefix+": key term is empty")
			}
		}
	}
	return errs
}
