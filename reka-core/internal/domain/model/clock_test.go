// Package model defines domain primitives, value types, and clock abstractions.
//
// File clock_test.go checks the production clock against the UTC wall clock.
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
