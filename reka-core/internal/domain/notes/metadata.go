package notes

import (
	"regexp"
	"strings"
)

var (
	// ignoreTagRe matches #reka/ignore or legacy #vr/ignore tags anywhere in the markdown body.
	ignoreTagRe = regexp.MustCompile(`(?:^|\s)#(?:reka|vr)/ignore(?:\s|$)`)

	// ignoreFrontmatterRe matches YAML frontmatter keys indicating the note should be ignored.
	// Supports both modern "reka: false" and legacy "voice-recall: false".
	ignoreFrontmatterRe = regexp.MustCompile(`(?m)^(?:reka|voice-recall):\s*false\s*$`)

	// h1TitleRe matches the first markdown level-1 heading (# Title) in the document.
	h1TitleRe = regexp.MustCompile(`(?m)^#\s+([^\n\r]+)`)
)

// ShouldIgnore inspects note markdown content to determine if it should be excluded
// from ingestion and card creation.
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

// ExtractTitle extracts an intuitive title for a note.
//
// Rules:
//  1. If the note contains an H1 heading (`# Title`), use its text.
//  2. Otherwise, fall back to the basename of the note path without the `.md` extension.
//     Example: "Biology/Cell Structure.md" -> "Cell Structure".
func ExtractTitle(content, path string) string {
	if m := h1TitleRe.FindStringSubmatch(content); len(m) > 1 {
		t := strings.TrimSpace(m[1])
		if t != "" {
			return t
		}
	}

	// Fallback to path basename
	base := path
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	return strings.TrimSuffix(base, ".md")
}

// WordCount computes the number of whitespace-separated words in the normalized note content.
// Normalization ensures formatting markers, comments, and frontmatter do not inflate the count.
func WordCount(content string) int {
	norm := Normalize(content)
	if norm == "" {
		return 0
	}
	return len(strings.Fields(norm))
}
