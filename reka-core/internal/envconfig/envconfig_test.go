package envconfig_test

import (
	"os"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/envconfig"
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

func TestBool(t *testing.T) {
	// Fallback
	if got := envconfig.Bool("TEST_BOOL_UNSET", true); got != true {
		t.Errorf("expected true, got %v", got)
	}
	if got := envconfig.Bool("TEST_BOOL_UNSET", false); got != false {
		t.Errorf("expected false, got %v", got)
	}

	// Truthy
	for _, truthy := range []string{"1", "true", "True", "TRUE", "t", "T"} {
		t.Setenv("TEST_BOOL_VAL", truthy)
		if got := envconfig.Bool("TEST_BOOL_VAL", false); got != true {
			t.Errorf("expected true for %q, got %v", truthy, got)
		}
	}

	// Falsy
	for _, falsy := range []string{"0", "false", "False", "FALSE", "f", "F"} {
		t.Setenv("TEST_BOOL_VAL", falsy)
		if got := envconfig.Bool("TEST_BOOL_VAL", true); got != false {
			t.Errorf("expected false for %q, got %v", falsy, got)
		}
	}

	// Malformed falls back
	t.Setenv("TEST_BOOL_VAL", "not_a_bool")
	if got := envconfig.Bool("TEST_BOOL_VAL", true); got != true {
		t.Errorf("expected true fallback for malformed bool, got %v", got)
	}
}

func TestInt(t *testing.T) {
	// Fallback
	if got := envconfig.Int("TEST_INT_UNSET", 42); got != 42 {
		t.Errorf("expected 42, got %d", got)
	}

	// Valid
	t.Setenv("TEST_INT_VAL", " 100 ")
	if got := envconfig.Int("TEST_INT_VAL", 42); got != 100 {
		t.Errorf("expected 100, got %d", got)
	}

	// Invalid
	t.Setenv("TEST_INT_VAL", "invalid")
	if got := envconfig.Int("TEST_INT_VAL", 42); got != 42 {
		t.Errorf("expected fallback 42, got %d", got)
	}
}

func TestDuration(t *testing.T) {
	// Fallback
	if got := envconfig.Duration("TEST_DUR_UNSET", 5*time.Second); got != 5*time.Second {
		t.Errorf("expected 5s, got %v", got)
	}

	// Valid
	t.Setenv("TEST_DUR_VAL", "250ms")
	if got := envconfig.Duration("TEST_DUR_VAL", time.Second); got != 250*time.Millisecond {
		t.Errorf("expected 250ms, got %v", got)
	}

	// Invalid
	t.Setenv("TEST_DUR_VAL", "invalid_dur")
	if got := envconfig.Duration("TEST_DUR_VAL", time.Second); got != time.Second {
		t.Errorf("expected 1s fallback, got %v", got)
	}
}

func TestList(t *testing.T) {
	// Unset
	if got := envconfig.List("TEST_LIST_UNSET"); got != nil {
		t.Errorf("expected nil for unset list, got %v", got)
	}

	// Empty
	t.Setenv("TEST_LIST_EMPTY", "   ")
	if got := envconfig.List("TEST_LIST_EMPTY"); got != nil {
		t.Errorf("expected nil for empty list, got %v", got)
	}

	// Comma separated with extra spaces
	t.Setenv("TEST_LIST_VAL", " a , b,  , c ")
	got := envconfig.List("TEST_LIST_VAL")
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Errorf("unexpected list output: %v", got)
	}
}
