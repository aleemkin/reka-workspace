// Package fakes provides deterministic clocks, IDs and external provider doubles for Core tests.
package fakes

import (
	"sync"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
)

// FakeClock provides a thread-safe, manually adjustable clock for deterministic unit tests.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFakeClock constructs a FakeClock initialized to the given time in UTC.
func NewFakeClock(t time.Time) *FakeClock {
	return &FakeClock{now: t.UTC()}
}

// Now returns the fake clock's current time in UTC.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set explicitly sets the fake clock to a specific time.
func (c *FakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t.UTC()
}

// Advance shifts the fake clock forward by the given duration (e.g. advancing by days or weeks).
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

var _ model.Clock = (*FakeClock)(nil)
