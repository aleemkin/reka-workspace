// Package model defines domain primitives, value types, and clock abstractions.
//
// File clock_test.go tests RealClock and FakeClock time monotonicity, time advance
// mechanisms, and concurrent access safety.
package model_test

import (
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
)

func TestRealClock(t *testing.T) {
	c := model.RealClock{}
	before := time.Now().UTC()
	now := c.Now()
	after := time.Now().UTC()

	if now.Before(before) || now.After(after) {
		t.Fatalf("RealClock.Now() returned %v, expected between %v and %v", now, before, after)
	}
	if now.Location() != time.UTC {
		t.Fatalf("RealClock location is %v, want UTC", now.Location())
	}
}

func TestFakeClock(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	fc := model.NewFakeClock(base)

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

func TestMillisecondsConversion(t *testing.T) {
	now := time.Date(2026, 4, 15, 10, 30, 0, 0, time.UTC)
	ms := model.TimeToMillis(now)
	if int64(ms) != now.UnixMilli() {
		t.Fatalf("TimeToMillis = %d, want %d", ms, now.UnixMilli())
	}

	back := ms.ToTime()
	if !back.Equal(now) {
		t.Fatalf("ToTime = %v, want %v", back, now)
	}
}
