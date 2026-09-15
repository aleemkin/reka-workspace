package document

import (
	"path"
	"regexp"
	"strings"
)

var (
	ignoreTagRe = regexp.MustCompile(`(?:^|\s)#(?:reka|vr)/ignore(?:\s|$)`)

	ignoreFrontmatterRe = regexp.MustCompile(`(?m)^(?:reka|voice-recall):\s*false\s*$`)

	frontmatterRe = regexp.MustCompile(`(?s)^---\s*\n.*?\n---\s*\n?`)
)

func ShouldIgnore(content string) bool {
	if ignoreTagRe.MatchString(content) {
		return true
	}

	fmMatch := frontmatterRe.FindString(content)
	if fmMatch != "" && ignoreFrontmatterRe.MatchString(fmMatch) {
		return true
	}

	return false
}

func ExtractTitle(notePath string) string {
	base := path.Base(notePath)
	return strings.TrimSuffix(base, path.Ext(base))
}

func WordCount(content string) int {
	return len(strings.Fields(content))
}
