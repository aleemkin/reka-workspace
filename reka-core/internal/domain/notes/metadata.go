package notes

import (
	"path"
	"regexp"
	"strings"
)

var (
	// ignoreTagRe matches #reka/ignore or legacy #vr/ignore tags anywhere in the document body.
	ignoreTagRe = regexp.MustCompile(`(?:^|\s)#(?:reka|vr)/ignore(?:\s|$)`)

	// ignoreFrontmatterRe matches YAML frontmatter keys indicating the note should be ignored.
	// Supports both modern "reka: false" and legacy "voice-recall: false".
	ignoreFrontmatterRe = regexp.MustCompile(`(?m)^(?:reka|voice-recall):\s*false\s*$`)

	frontmatterRe = regexp.MustCompile(`(?s)^---\s*\n.*?\n---\s*\n?`)
)

// ShouldIgnore inspects document content to determine if it should be excluded
// from ingestion and note creation.
//
// Exclusion rules:
//  1. Presence of tag `#reka/ignore` or legacy `#vr/ignore` in note body.
//  2. Frontmatter setting `reka: false` or legacy `voice-recall: false`.
//
// Returns true if the note should be excluded.
func ShouldIgnore(content string) bool {
	if ignoreTagRe.MatchString(content) {
		return true
	}

	// Check YAML frontmatter block if present
	fmMatch := frontmatterRe.FindString(content)
	if fmMatch != "" && ignoreFrontmatterRe.MatchString(fmMatch) {
		return true
	}

	return false
}

// ExtractTitle derives a title from the filename without interpreting the content.
func ExtractTitle(notePath string) string {
	base := path.Base(notePath)
	return strings.TrimSuffix(base, path.Ext(base))
}

// WordCount counts whitespace-separated source tokens without stripping markup.
func WordCount(content string) int {
	return len(strings.Fields(content))
}
