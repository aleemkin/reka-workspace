package envconfig_test

import (
	"os"
	"testing"

	"github.com/aleemkin/reka/internal/core/envconfig"
)

func TestString(t *testing.T) {
	// 1. Fallback when unset
	if got := envconfig.String("NON_EXISTENT_KEY_XYZ", "default_val"); got != "default_val" {
		t.Errorf("expected default_val, got %q", got)
	}

	// 2. Primary key
	t.Setenv("TEST_PRIMARY_KEY", "  hello_world  ")
	if got := envconfig.String("TEST_PRIMARY_KEY", "default"); got != "hello_world" {
		t.Errorf("expected hello_world, got %q", got)
	}

	// 3. Fallback when primary key is whitespace only
	t.Setenv("TEST_BLANK_KEY", "   ")
	if got := envconfig.String("TEST_BLANK_KEY", "fallback"); got != "fallback" {
		t.Errorf("expected fallback for whitespace key, got %q", got)
	}

	// 4. Alias precedence
	os.Unsetenv("TEST_PRIMARY_ABSENT")
	t.Setenv("TEST_ALIAS_KEY", "from_alias")
	if got := envconfig.String("TEST_PRIMARY_ABSENT", "default", "TEST_ALIAS_KEY"); got != "from_alias" {
		t.Errorf("expected from_alias, got %q", got)
	}
}
