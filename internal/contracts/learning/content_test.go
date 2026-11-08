package learning_test

import (
	"github.com/aleemkin/reka/internal/contracts/learning"
	"strings"
	"testing"
)

func TestDocumentByteLimit(t *testing.T) {
	for _, test := range []struct {
		name, content string
		valid         bool
	}{
		{"ASCII boundary", strings.Repeat("a", 32768), true},
		{"ASCII oversized", strings.Repeat("a", 32769), false},
		{"Unicode boundary", strings.Repeat("🙂", 8192), true},
		{"Unicode oversized", strings.Repeat("🙂", 8193), false},
		{"invalid UTF-8", string([]byte{0xff}), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := learning.ValidateContent(test.content); (err == nil) != test.valid {
				t.Fatalf("valid=%v error=%v", test.valid, err)
			}
		})
	}
}
