package notes

import (
	"strings"
)

// LocateAnchor searches note content for a quote excerpt and returns the 1-based start and end line numbers.
//
// Matching strategy:
//  1. Fast exact substring search (`strings.Index`).
//  2. If exact search fails, a sliding window of lines is normalized and matched
//     against the normalized quote using TokenJaccard >= 0.90 to tolerate minor whitespace or formatting shifts.
func LocateAnchor(content, quote string) (startLine, endLine int, found bool) {
	quote = strings.TrimSpace(quote)
	if quote == "" {
		return 0, 0, false
	}

	// 1. Exact match fast path
	idx := strings.Index(content, quote)
	if idx != -1 {
		return calculateLineNumbers(content, idx, len(quote))
	}

	// 2. Normalized sliding window match
	normQuote := Normalize(quote)
	if normQuote == "" {
		return 0, 0, false
	}

	lines := strings.Split(content, "\n")
	quoteWords := strings.Fields(normQuote)
	quoteLen := len(quoteWords)

	// Try sliding window up to 10 lines wide
	for i := range lines {
		combined := ""
		for j := i; j < len(lines) && j < i+10; j++ {
			if combined != "" {
				combined += " "
			}
			combined += lines[j]
			normCombined := Normalize(combined)
			combWords := strings.Fields(normCombined)
			if len(combWords) >= quoteLen {
				sim := TokenJaccard(normQuote, normCombined)
				if sim >= 0.90 {
					return i + 1, j + 1, true
				}
			}
		}
	}

	return 0, 0, false
}

// calculateLineNumbers converts a byte offset and length in a multi-line string
// into 1-based start and end line numbers.
func calculateLineNumbers(content string, byteOffset, byteLen int) (int, int, bool) {
	startLine := 1
	for i := 0; i < byteOffset && i < len(content); i++ {
		if content[i] == '\n' {
			startLine++
		}
	}
	endLine := startLine
	endOffset := byteOffset + byteLen
	for i := byteOffset; i < endOffset && i < len(content); i++ {
		if content[i] == '\n' {
			endLine++
		}
	}
	return startLine, endLine, true
}
