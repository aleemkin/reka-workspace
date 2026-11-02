package evaluation

import (
	"strings"
	"unicode"
)

// ValidateEvidence verifies if the claimed evidence quote physically appears in the transcript.
//
// Anti-Hallucination Strategy:
//  1. Exact normalized containment: Strips punctuation and collapses spaces.
//  2. Sliding-window fuzzy check: Evaluates Levenshtein similarity (threshold >= 0.85)
//     across word-sized windows to absorb ASR transcription artifacts.
func ValidateEvidence(evidence, transcript string, threshold float64) bool {
	normEvidence := NormalizeText(evidence)
	normTranscript := NormalizeText(transcript)

	if normEvidence == "" {
		return true
	}
	if normTranscript == "" {
		return false
	}

	// 1. Exact normalized containment check
	if strings.Contains(normTranscript, normEvidence) {
		return true
	}

	if threshold <= 0 {
		threshold = 0.85
	}

	// 2. Fuzzy substring check using sliding window
	wordsEv := strings.Fields(normEvidence)
	wordsTr := strings.Fields(normTranscript)

	if len(wordsEv) == 0 {
		return true
	}
	if len(wordsTr) < len(wordsEv) {
		return StringSimilarity(normEvidence, normTranscript) >= threshold
	}

	windowSize := len(wordsEv)
	// Allow +/- 1 word window variation for filler words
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

// NormalizeText lowercases input, removes all punctuation marks, and collapses
// consecutive whitespace runes into a single ASCII space.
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
