// Package reconcile provides text similarity metrics and slug generators for concepts.
package reconcile

import (
	"strings"
	"unicode"

	"github.com/aleemkin/reka/internal/knowledge/notes/document"
)

// StatementSimilarityThreshold is the Jaccard similarity threshold above which two concept statements are deemed related.
const StatementSimilarityThreshold = 0.35

// MinorChangeSimilarityThreshold is the Jaccard threshold above which an update is classified as minor rather than major.
const MinorChangeSimilarityThreshold = 0.70

// TokenJaccard computes the Jaccard word-set similarity coefficient in [0.0, 1.0] between two strings.
func TokenJaccard(a, b string) float64 {
	normA := document.Normalize(a)
	normB := document.Normalize(b)
	wordsA := strings.Fields(normA)
	wordsB := strings.Fields(normB)

	if len(wordsA) == 0 && len(wordsB) == 0 {
		return 1.0
	}
	if len(wordsA) == 0 || len(wordsB) == 0 {
		return 0.0
	}

	setA := make(map[string]struct{}, len(wordsA))
	for _, w := range wordsA {
		setA[w] = struct{}{}
	}

	setB := make(map[string]struct{}, len(wordsB))
	for _, w := range wordsB {
		setB[w] = struct{}{}
	}

	intersection := 0
	for w := range setA {
		if _, ok := setB[w]; ok {
			intersection++
		}
	}

	union := len(setA) + len(setB) - intersection
	if union == 0 {
		return 0.0
	}
	return float64(intersection) / float64(union)
}

// Slugify converts an arbitrary string into a URL- and key-safe hyphenated identifier.
func Slugify(s string) string {
	var sb strings.Builder
	lastDash := false

	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			sb.WriteRune('-')
			lastDash = true
		}
	}

	res := strings.Trim(sb.String(), "-")
	if res == "" {
		return "concept"
	}
	return res
}
