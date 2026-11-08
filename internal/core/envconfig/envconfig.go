// Package envconfig provides type-safe environment variable lookup with default fallbacks.
package envconfig

import (
	"os"
	"strings"
)

// String returns a trimmed environment value, or fallback when it is empty.
func String(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
