package notes

import (
	"strings"
	"unicode"
)

// StatementSimilarityThreshold is the minimum token Jaccard similarity required
// to accept an LLM-suggested match_key against an existing concept statement.
// If similarity is below 0.35, the match is rejected as an accidental collision,
// and the candidate is treated as a newly created concept.
const StatementSimilarityThreshold = 0.35

// MinorChangeSimilarityThreshold is the boundary separating minor edits from major rewrites.
// When an updated statement has similarity >= 0.70 with the old statement:
//   - Change is classified as "minor" (formatting, typo fix, small clarification).
//   - Spaced repetition schedule (stability, difficulty, due date) is fully preserved.
//
// When similarity is between 0.35 and 0.70:
//   - Change is classified as "major" (substantive theoretical change).
//   - The concept becomes due for review under the existing update policy.
const MinorChangeSimilarityThreshold = 0.70

// TokenJaccard computes the word-level Jaccard similarity between two strings:
//
//	J(A, B) = |tokens(A) ∩ tokens(B)| / |tokens(A) ∪ tokens(B)|
//
// Both inputs are first normalized to collapse whitespace without discarding text characters.
// Returns 1.0 if both strings are empty, and 0.0 if either is empty.
func TokenJaccard(a, b string) float64 {
	normA := Normalize(a)
	normB := Normalize(b)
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

// Slugify converts a concept title into a clean, URL-friendly lowercase alphanumeric slug
// used as a stable, human-readable concept key (e.g. "Mitochondrial Matrix" -> "mitochondrial-matrix").
// Non-alphanumeric characters are converted to hyphens with consecutive hyphens collapsed.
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
