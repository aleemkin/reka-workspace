package document

import "strings"

func Normalize(content string) string {
	return strings.Join(strings.Fields(content), " ")
}
