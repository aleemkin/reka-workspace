// Package model defines domain primitives, value types, and clock abstractions.
//
// File idgen_test.go tests Crockford Base32 ULID generation uniqueness, sorting,
// and format validity.
package model_test

import (
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
)

func TestULIDGenFormatAndUniqueness(t *testing.T) {
	gen := model.NewULIDGen()
	seen := make(map[string]struct{}, 1000)

	const validChars = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

	for i := 0; i < 1000; i++ {
		id := gen.NewID()
		if len(id) != 26 {
			t.Fatalf("ULID length = %d, want 26 (id: %s)", len(id), id)
		}
		for _, ch := range id {
			if !strings.ContainsRune(validChars, ch) {
				t.Fatalf("invalid character %q in ULID %s", ch, id)
			}
		}
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate ULID generated: %s", id)
		}
		seen[id] = struct{}{}
	}
}

func TestULIDGenChronologicalSort(t *testing.T) {
	gen := model.NewULIDGen()
	id1 := gen.NewID()
	time.Sleep(2 * time.Millisecond)
	id2 := gen.NewID()

	if id1 >= id2 {
		t.Fatalf("expected id1 < id2 chronologically, got id1=%s, id2=%s", id1, id2)
	}
}

func TestFakeIDGen(t *testing.T) {
	fake := model.NewFakeIDGen("test_")
	id1 := fake.NewID()
	id2 := fake.NewID()
	id3 := fake.NewID()

	if id1 != "test_0001" || id2 != "test_0002" || id3 != "test_0003" {
		t.Fatalf("unexpected fake IDs: %s, %s, %s", id1, id2, id3)
	}
}
