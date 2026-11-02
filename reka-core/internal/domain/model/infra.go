package model

// ReviewSource indicates the origin of an entry in the immutable review_log table.
type ReviewSource string

const (
	// ReviewAttempt: Generated from a regular interactive practice attempt.
	ReviewAttempt ReviewSource = "attempt"
)

// ExtractionState tracks the background LLM concept extraction lifecycle for a note revision.
type ExtractionState string

const (
	// ExtractionPending: Note synced; waiting in PostgreSQL jobs queue for worker.
	ExtractionPending ExtractionState = "pending"

	// ExtractionSkipped: Skipped because the note was excluded (`#vr/ignore`) or not enrolled.
	ExtractionSkipped ExtractionState = "skipped"
)

// JobPriorityBackground schedules asynchronous note extraction and question generation.
const JobPriorityBackground = 1
