package provider

import (
	"encoding/json"
	"strings"
)

// NormalizeJSON removes only one complete, outer Markdown JSON fence.
// Partial fences, extra prose and inner backticks remain invalid JSON.
func NormalizeJSON(content string) string {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "```") || !strings.HasSuffix(trimmed, "```") {
		return trimmed
	}
	newline := strings.IndexByte(trimmed, '\n')
	if newline < 0 {
		return trimmed
	}
	header := strings.TrimSpace(trimmed[3:newline])
	if header != "" && !strings.EqualFold(header, "json") {
		return trimmed
	}
	body := strings.TrimSpace(trimmed[newline+1 : len(trimmed)-3])
	if strings.Contains(body, "```") && !json.Valid([]byte(body)) {
		return trimmed
	}
	return body
}
