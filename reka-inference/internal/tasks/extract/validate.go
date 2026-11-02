package extract

import (
	"fmt"
	"strings"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
)

// Validate verifies semantic invariants of extracted concepts.
func Validate(resp *taskmodels.ExtractionResponse, rawText string, totalWords int) []string {
	var errs []string

	if resp.SkippedReason != nil && *resp.SkippedReason != "" {
		return nil // Gracefully skipped non-instructional or personal note
	}

	// Concept density check: <= 12 concepts per 1000 words (if > 1000 words)
	if totalWords > 1000 {
		maxConcepts := (totalWords / 1000) * 12
		if len(resp.Concepts) > maxConcepts {
			errs = append(errs, fmt.Sprintf("too many concepts (%d > %d allowed for %d words)", len(resp.Concepts), maxConcepts, totalWords))
		}
	}

	for i, c := range resp.Concepts {
		words := len(strings.Fields(c.Statement))
		if words > 150 {
			errs = append(errs, fmt.Sprintf("concept %d (%q): statement too long (%d words > 150)", i, c.Title, words))
		}
		if words == 0 {
			errs = append(errs, fmt.Sprintf("concept %d (%q): statement is empty", i, c.Title))
		}

		lowerStmt := strings.ToLower(c.Statement)
		if strings.Contains(lowerStmt, "this note") || strings.Contains(lowerStmt, "the above") || strings.Contains(lowerStmt, "as mentioned") {
			errs = append(errs, fmt.Sprintf("concept %d (%q): statement contains relative reference ('the above', 'this note', etc.)", i, c.Title))
		}

		c.Kind = strings.ToLower(c.Kind)
		switch c.Kind {
		case "definition", "mechanism", "rule", "fact":
		case "invariant":
			c.Kind = "rule"
		case "tradeoff", "trade-off":
			c.Kind = "fact"
		default:
			c.Kind = "mechanism"
		}
		resp.Concepts[i].Kind = c.Kind

		c.Importance = strings.ToLower(c.Importance)
		switch c.Importance {
		case "core", "supporting", "detail":
		default:
			c.Importance = "supporting"
		}
		resp.Concepts[i].Importance = c.Importance

		for j, a := range c.Anchors {
			if len(a.Quote) > 200 {
				resp.Concepts[i].Anchors[j].Quote = a.Quote[:200]
			}
		}
	}

	return errs
}
