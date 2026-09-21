// Package evaluation provides string normalization and fuzzy evidence verification.
package grading

import (
	"strings"
	"unicode"
)

// ValidateEvidence verifies that an alleged evidence quote exists within the learner's
// speech transcript. It first performs an exact substring match, then falls back to
// a sliding window fuzzy Levenshtein comparison against the specified threshold (default 0.85).
func ValidateEvidence(evidence, transcript string, threshold float64) bool {
	normEvidence := NormalizeText(evidence)
	normTranscript := NormalizeText(transcript)

	if normEvidence == "" {
		return true
	}
	if normTranscript == "" {
		return false
	}

	// Exact normalized substring match
	if strings.Contains(normTranscript, normEvidence) {
		return true
	}

	if threshold <= 0 {
		threshold = 0.85
	}

	wordsEv := strings.Fields(normEvidence)
	wordsTr := strings.Fields(normTranscript)

	if len(wordsEv) == 0 {
		return true
	}
	if len(wordsTr) < len(wordsEv) {
		return StringSimilarity(normEvidence, normTranscript) >= threshold
	}

	// Sliding window search matching window lengths near the evidence word count
	windowSize := len(wordsEv)
	for w := windowSize - 1; w <= windowSize+1; w++ {
		if w <= 0 || w > len(wordsTr) {
			continue
		}
		for i := 0; i+w <= len(wordsTr); i++ {
			candidate := strings.Join(wordsTr[i:i+w], " ")
			if StringSimilarity(normEvidence, candidate) >= threshold {
				return true
			}
		}
	}

	return false
}

// NormalizeText strips punctuation, collapses whitespace, and converts to lowercase.
func NormalizeText(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsPunct(r) {
			continue
		}
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteRune(' ')
				prevSpace = true
			}
		} else {
			b.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}
