package notes

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"
)

// Normalize strips frontmatter, markdown formatting, wikilink targets, code blocks,
// and structural markup, collapsing all remaining whitespace into single spaces.
//
// Pipeline Stages:
//  1. YAML frontmatter removal (`--- ... ---`)
//  2. HTML comments removal (`<!-- ... -->`)
//  3. Wikilinks resolution: `[[target|alias]]` -> `alias`; `[[target]]` -> `target`
//  4. Markdown images removal: `![alt](url)` -> space
//  5. Markdown links extraction: `[text](url)` -> `text`
//  6. Fenced code blocks removal (triple backticks)
//  7. Inline code removal (single backticks)
//  8. Heading markers removal (`#`, `##`, etc.)
//  9. Bold and italic markup removal (`*`, `_`, `**`, `__`)
//  10. Blockquote markers removal (`>`)
//  11. Obsidian callout tags removal (`> [!NOTE]`, etc.)
//  12. List bullets and numbers removal (`-`, `*`, `1.`, etc.)
//  13. Horizontal rules removal (`---`, `***`)
//  14. Consecutive whitespace collapse into a single space
func Normalize(content string) string {
	s := stripFrontmatter(content)
	s = htmlCommentRe.ReplaceAllString(s, " ")

	// Strip wikilinks: [[target|alias]] -> alias; [[target]] -> target
	s = wikilinkRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := m[2 : len(m)-2]
		if idx := strings.Index(inner, "|"); idx >= 0 {
			return inner[idx+1:]
		}
		return inner
	})

	s = imageRe.ReplaceAllString(s, " ")
	s = linkRe.ReplaceAllString(s, "$1")
	s = fencedCodeRe.ReplaceAllString(s, " ")
	s = inlineCodeRe.ReplaceAllString(s, " ")
	s = headingRe.ReplaceAllString(s, "")
	s = boldItalicRe.ReplaceAllString(s, "$1")
	s = blockquoteRe.ReplaceAllString(s, "")
	s = calloutRe.ReplaceAllString(s, "")
	s = listRe.ReplaceAllString(s, "")
	s = hrRe.ReplaceAllString(s, " ")

	return collapseWhitespace(s)
}

var (
	htmlCommentRe = regexp.MustCompile(`<!--.*?-->`)
	wikilinkRe    = regexp.MustCompile(`\[\[[^\]]+\]\]`)
	imageRe       = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	linkRe        = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	fencedCodeRe  = regexp.MustCompile(`(?s)` + "```" + `.*?` + "```")
	inlineCodeRe  = regexp.MustCompile("`[^`]+`")
	headingRe     = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	boldItalicRe  = regexp.MustCompile(`[*_]{1,3}([^*_]+)[*_]{1,3}`)
	blockquoteRe  = regexp.MustCompile(`(?m)^>\s*`)
	calloutRe     = regexp.MustCompile(`(?m)^\s*>\s*\[![A-Z]+\][-+]?\s*`)
	listRe        = regexp.MustCompile(`(?m)^\s*(?:[-*+]|\d+\.)\s+`)
	hrRe          = regexp.MustCompile(`(?m)^[-*_]{3,}\s*$`)
	frontmatterRe = regexp.MustCompile(`(?s)^---\s*\n.*?\n---\s*\n?`)
)

func stripFrontmatter(s string) string {
	return frontmatterRe.ReplaceAllString(s, "")
}

func collapseWhitespace(s string) string {
	var buf bytes.Buffer
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				buf.WriteRune(' ')
			}
			prevSpace = true
		} else {
			buf.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimSpace(buf.String())
}
