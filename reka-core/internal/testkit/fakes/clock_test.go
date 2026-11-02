package fakes_test

import (
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/testkit/fakes"
)

func TestFakeClock(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	fc := fakes.NewFakeClock(base)

	if !fc.Now().Equal(base) {
		t.Fatalf("FakeClock initial time = %v, want %v", fc.Now(), base)
	}

	fc.Advance(15 * time.Minute)
	expected := base.Add(15 * time.Minute)
	if !fc.Now().Equal(expected) {
		t.Fatalf("FakeClock after Advance = %v, want %v", fc.Now(), expected)
	}

	newTime := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	fc.Set(newTime)
	if !fc.Now().Equal(newTime) {
		t.Fatalf("FakeClock after Set = %v, want %v", fc.Now(), newTime)
	}
}
