// Package envconfig provides type-safe environment variable lookup with alias support and default fallbacks.
package envconfig

import (
	"os"
	"strconv"
	"strings"
	"time"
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

// Bool parses a boolean environment variable (1, t, T, TRUE, true, True, 0, f, F, FALSE, false, False).
// If unset or unparseable, returns fallback.
func Bool(key string, fallback bool, aliases ...string) bool {
	raw := String(key, "", aliases...)
	if raw == "" {
		return fallback
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return b
}

// Int parses an integer environment variable. If unset or invalid, returns fallback.
func Int(key string, fallback int, aliases ...string) int {
	raw := String(key, "", aliases...)
	if raw == "" {
		return fallback
	}
	i, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return i
}

// Duration parses a time.Duration string (e.g. "5s", "100ms", "1m"). If unset or invalid, returns fallback.
func Duration(key string, fallback time.Duration, aliases ...string) time.Duration {
	raw := String(key, "", aliases...)
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return fallback
	}
	return d
}

// List parses a comma-separated environment variable into trimmed non-empty strings.
func List(key string, aliases ...string) []string {
	raw := String(key, "", aliases...)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	var result []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
