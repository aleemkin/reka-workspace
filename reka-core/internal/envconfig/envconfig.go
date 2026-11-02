// Package envconfig provides type-safe environment variable lookup with alias support and default fallbacks.
package envconfig

import (
	"os"
	"strings"
)

// String returns the trimmed value of the first non-empty environment variable
// among key and optional aliases. If none are set or non-empty, returns fallback.
func String(key string, fallback string, aliases ...string) string {
	keys := append([]string{key}, aliases...)
	for _, k := range keys {
		if val, ok := os.LookupEnv(k); ok {
			trimmed := strings.TrimSpace(val)
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return fallback
}
