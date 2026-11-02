package keyterms

import (
	"strings"

	"github.com/aleemkin/reka-core/internal/speech/analysis/phonetic"
	"github.com/aleemkin/reka-core/internal/speech/asr"
)

type tokenWithTime struct {
	text    string
	startMS int
	endMS   int
}

// Spot scans an ASR transcript for occurrences of expected key terms and aliases.
func Spot(t *asr.Transcript, terms []KeyTerm) []KeyTermMatch {
	if t == nil || len(terms) == 0 {
		return nil
	}

	tokens := tokenizeTranscript(t)
	if len(tokens) == 0 {
		return nil
	}

	var results []KeyTermMatch

	for _, kt := range terms {
		candidates := append([]string{kt.Term}, kt.Aliases...)
		var bestMatch *KeyTermMatch

		for _, cand := range candidates {
			normCand := NormalizeText(cand)
			if normCand == "" {
				continue
			}
			candWords := strings.Fields(normCand)
			nWords := len(candWords)
			if nWords == 0 {
				continue
			}

			for i := 0; i <= len(tokens)-nWords; i++ {
				windowTokens := tokens[i : i+nWords]
				windowWords := make([]string, nWords)
				for j, wt := range windowTokens {
					windowWords[j] = wt.text
				}
				windowText := strings.Join(windowWords, " ")
				startMS := windowTokens[0].startMS
				endMS := windowTokens[nWords-1].endMS

				// 1. Exact match (Tier 1)
				if windowText == normCand {
					match := KeyTermMatch{
						Term:    kt.Term,
						Matched: windowText,
						Kind:    "exact",
						Score:   1.0,
						StartMS: startMS,
						EndMS:   endMS,
					}
					bestMatch = chooseBetterMatch(bestMatch, &match)
					continue
				}

				// 2. Fuzzy match (Tier 2)
				if isFuzzyMatch(windowWords, candWords) {
					dist := phonetic.DamerauLevenshtein(windowText, normCand)
					maxLen := max(len(windowText), len(normCand))
					score := 1.0 - float64(dist)/float64(maxLen)
					match := KeyTermMatch{
						Term:    kt.Term,
						Matched: windowText,
						Kind:    "fuzzy",
						Score:   score,
						StartMS: startMS,
						EndMS:   endMS,
					}
					bestMatch = chooseBetterMatch(bestMatch, &match)
					continue
				}

				// 3. Phonetic match (Tier 3)
				if isPhoneticMatch(windowWords, candWords) {
					match := KeyTermMatch{
						Term:    kt.Term,
						Matched: windowText,
						Kind:    "phonetic",
						Score:   0.85,
						StartMS: startMS,
						EndMS:   endMS,
					}
					bestMatch = chooseBetterMatch(bestMatch, &match)
				}
			}
		}

		if bestMatch != nil {
			results = append(results, *bestMatch)
		}
	}

	return results
}

func chooseBetterMatch(existing, newMatch *KeyTermMatch) *KeyTermMatch {
	if existing == nil {
		return newMatch
	}
	kindPriority := map[string]int{"exact": 3, "fuzzy": 2, "phonetic": 1}
	if kindPriority[newMatch.Kind] > kindPriority[existing.Kind] {
		return newMatch
	}
	if kindPriority[newMatch.Kind] == kindPriority[existing.Kind] && newMatch.Score > existing.Score {
		return newMatch
	}
	return existing
}

func isFuzzyMatch(winWords, candWords []string) bool {
	if len(winWords) != len(candWords) {
		return false
	}
	for i := range winWords {
		w1, w2 := winWords[i], candWords[i]
		if w1 == w2 {
			continue
		}
		minL := min(len(w1), len(w2))
		dist := phonetic.DamerauLevenshtein(w1, w2)
		if minL >= 9 {
			if dist > 2 {
				return false
			}
		} else if minL >= 5 {
			if dist > 1 {
				return false
			}
		} else {
			return false
		}
	}
	return true
}

func isPhoneticMatch(winWords, candWords []string) bool {
	if len(winWords) != len(candWords) {
		return false
	}
	for i := range winWords {
		w1, w2 := winWords[i], candWords[i]
		if w1 == w2 {
			continue
		}
		p1, s1 := phonetic.DoubleMetaphone(w1)
		p2, s2 := phonetic.DoubleMetaphone(w2)
		match := (p1 != "" && (p1 == p2 || p1 == s2)) ||
			(s1 != "" && (s1 == p2 || s1 == s2))
		if !match {
			return false
		}
	}
	return true
}

func tokenizeTranscript(t *asr.Transcript) []tokenWithTime {
	if len(t.Words) > 0 {
		var toks []tokenWithTime
		for _, w := range t.Words {
			norm := NormalizeText(w.Word)
			if norm == "" {
				continue
			}
			for _, sub := range strings.Fields(norm) {
				toks = append(toks, tokenWithTime{
					text:    sub,
					startMS: w.StartMS,
					endMS:   w.EndMS,
				})
			}
		}
		if len(toks) > 0 {
			return toks
		}
	}

	norm := NormalizeText(t.Text)
	words := strings.Fields(norm)
	toks := make([]tokenWithTime, len(words))
	for i, w := range words {
		toks[i] = tokenWithTime{text: w, startMS: 0, endMS: 0}
	}
	return toks
}
