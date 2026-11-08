package model

import (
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
