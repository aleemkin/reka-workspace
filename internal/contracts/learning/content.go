package learning

import (
	"fmt"
	"unicode/utf8"
)

// MaxContentBytes bounds transport size; model admission separately measures tokens.
const MaxContentBytes = 5_000_000

// ValidateContent is shared by upload admission and the Inference entry point.
func ValidateContent(content string) error {
	if len(content) > MaxContentBytes {
		return fmt.Errorf("content is %d UTF-8 bytes; maximum is %d bytes", len(content), MaxContentBytes)
	}
	if !utf8.ValidString(content) {
		return fmt.Errorf("content must be valid UTF-8")
	}
	return nil
}
