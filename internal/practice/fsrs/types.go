// Package fsrs implements the Free Spaced Repetition Scheduler algorithm,
// providing mathematical models for memory stability, retrievability, difficulty,
// and optimal review interval calculations (supporting FSRS-5 and FSRS-6).
package fsrs

import "time"

// Rating represents the learner's recall performance grade for a review attempt.
type Rating int

const (
	// Again indicates complete recall failure or lapse (rating 1).
	Again Rating = 1
	// Hard indicates successful recall with significant difficulty or partial accuracy (rating 2).
	Hard Rating = 2
	// Good indicates successful, accurate recall with expected effort (rating 3).
	Good Rating = 3
	// Easy indicates effortless, instantaneous perfect recall (rating 4).
	Easy Rating = 4
)

// State represents the memory maturation stage of a flashcard or concept.
type State string

const (
	// New represents a concept that has not yet been reviewed.
	New State = "new"
	// Learning represents a newly introduced concept undergoing initial acquisition.
	Learning State = "learning"
	// Review represents a mature concept retained in long-term memory review cycles.
	Review State = "review"
	// Relearning represents a previously learned concept that lapsed (Again) and is being re-acquired.
	Relearning State = "relearning"
)

// Card represents the state and memory metrics of a concept being scheduled.
type Card struct {
	// Stability is the estimated time (in days) for retrievability to decay to 90%.
	Stability float64
	// Difficulty represents the intrinsic complexity of the item on a scale from 1.0 (easiest) to 10.0 (hardest).
	Difficulty float64
	// State is the current learning state of the item (New, Learning, Review, or Relearning).
	State State
	// LastReview is the timestamp when the concept was most recently practiced.
	LastReview time.Time
	// Reps is the total number of reviews completed for this card.
	Reps int
	// Lapses is the total number of times the card was forgotten (rated Again) after initial learning.
	Lapses int
}

// Info encapsulates the calculation outputs and metadata for a review transition.
type Info struct {
	// Interval is the computed duration (in days) until the next scheduled review.
	Interval float64
	// Due is the absolute timestamp when the card will become due for review.
	Due time.Time
	// R is the estimated retrievability (recall probability in [0, 1]) at the moment of review.
	R float64
	// SBefore is the memory stability value immediately preceding the review.
	SBefore float64
	// SAfter is the updated memory stability value computed by the scheduler.
	SAfter float64
	// DBefore is the item difficulty immediately preceding the review.
	DBefore float64
	// DAfter is the updated item difficulty computed by the scheduler.
	DAfter float64
	// Elapsed is the time elapsed (in days) since the previous review.
	Elapsed float64
}

// Version specifies the FSRS model specification version.
type Version string

const (
	// FSRS6 represents the 21-parameter FSRS-6 scheduler model.
	FSRS6 Version = "fsrs6"
	// FSRS5 represents the 19-parameter FSRS-5 scheduler model.
	FSRS5 Version = "fsrs5"
)

const (
	// StabilityMin is the lower bound clamp for memory stability (in days).
	StabilityMin = 0.001
	// MinDifficulty is the lower bound for card difficulty (easiest).
	MinDifficulty = 1.0
	// MaxDifficulty is the upper bound for card difficulty (hardest).
	MaxDifficulty = 10.0
)
