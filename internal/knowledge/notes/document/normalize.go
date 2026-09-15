package document

import "strings"

func Normalize(content string) string {
	return strings.TrimSpace(content)
}
