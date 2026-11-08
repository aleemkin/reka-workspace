package fsrs

import "time"

// Rating represents the discrete 4-grade evaluation of a review attempt.
type Rating int

const (
	Again Rating = 1 // Complete failure to recall or severe misconception
	Hard  Rating = 2 // Recalled with significant difficulty or partial accuracy
	Good  Rating = 3 // Successful recall with normal effort
	Easy  Rating = 4 // Effortless, instantaneous recall with perfect coverage
)

// State represents the lifecycle memory state of a concept.
type State string

const (
	New        State = "new"        // Introduced but never practiced
	Learning   State = "learning"   // Failed first review attempt
	Review     State = "review"     // Consolidated into spaced repetition
	Relearning State = "relearning" // Suffered a lapse after mastery
)

// Card represents the FSRS memory state for a single concept.
type Card struct {
	Stability  float64   // Memory stability in days (S >= StabilityMin)
	Difficulty float64   // Intrinsic concept difficulty in [1.0, 10.0]
	State      State     // Current lifecycle state (new, learning, review, relearning)
	LastReview time.Time // UTC timestamp of the most recent review
	Reps       int       // Total review count
	Lapses     int       // Total count of review failures (rated Again)
}

// Info encapsulates the detailed numerical output and state transitions resulting
// from a scheduling computation.
type Info struct {
	Interval float64   // Scheduled interval in fractional days until next review
	Due      time.Time // Projected UTC timestamp when card becomes due
	R        float64   // Retrievability (estimated recall probability in [0, 1])
	SBefore  float64   // Stability before this review
	SAfter   float64   // Projected stability after this review
	DBefore  float64   // Difficulty before this review
	DAfter   float64   // Projected difficulty after this review
	Elapsed  float64   // Elapsed duration in fractional days since previous review
}

// Version identifies which FSRS algorithm variant to use.
type Version string

const (
	FSRS6 Version = "fsrs6"
	FSRS5 Version = "fsrs5"
)

// Invariant constants from reference implementation.
const (
	StabilityMin  = 0.001
	MinDifficulty = 1.0
	MaxDifficulty = 10.0
)
