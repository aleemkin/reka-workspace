package notes

import "strings"

// Normalize collapses Unicode whitespace and trims its ends. All non-whitespace
// characters, including case, punctuation, markup and code, remain significant.
func Normalize(content string) string {
	return strings.Join(strings.Fields(content), " ")
}
