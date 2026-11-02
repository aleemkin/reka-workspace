package model

import (
	"sync"
	"time"
)

// Clock abstracts system time for deterministic testing and reproducible simulation.
type Clock interface {
	// Now returns the current time in UTC.
	Now() time.Time
}

// RealClock provides current system wall clock time in UTC.
type RealClock struct{}

// Now returns the current UTC wall clock time.
func (RealClock) Now() time.Time {
	return time.Now().UTC()
}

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
