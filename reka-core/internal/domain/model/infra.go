package model

import "time"

// ReviewSource indicates the origin of an entry in the immutable review_log table.
type ReviewSource string

const (
	// ReviewAttempt: Generated from a regular interactive practice attempt.
	ReviewAttempt ReviewSource = "attempt"

	// ReviewOverride: Generated when a learner manually overrides their automated grade.
	ReviewOverride ReviewSource = "override"

	// ReviewImport: Imported from an external spaced repetition software format (e.g. Anki).
	ReviewImport ReviewSource = "import"
)

// ExtractionState tracks the background LLM concept extraction lifecycle for a note revision.
type ExtractionState string

const (
	// ExtractionPending: Note note synced; waiting in PostgreSQL jobs queue for worker.
	ExtractionPending ExtractionState = "pending"

	// ExtractionRunning: Currently being analyzed by the LLM extraction provider.
	ExtractionRunning ExtractionState = "running"

	// ExtractionDone: Concepts successfully extracted, formatted, and reconciled.
	ExtractionDone ExtractionState = "done"

	// ExtractionFailed: Extraction encountered an unrecoverable failure or exhausted max retries.
	ExtractionFailed ExtractionState = "failed"

	// ExtractionSkipped: Skipped because the note was excluded (`#vr/ignore`) or not enrolled.
	ExtractionSkipped ExtractionState = "skipped"
)

// JobStatus tracks the execution lifecycle of a durable background job in the queue.
type JobStatus string

const (
	// JobQueued: Job is waiting to be claimed by an available worker goroutine.
	JobQueued JobStatus = "queued"

	// JobRunning: Actively being executed by a worker holding a heartbeat-renewed lease.
	JobRunning JobStatus = "running"

	// JobDone: Execution completed successfully; preserved temporarily for auditing.
	JobDone JobStatus = "done"

	// JobFailed: Job failed but still has remaining retry attempts scheduled with exponential backoff.
	JobFailed JobStatus = "failed"

	// JobDead: Job exhausted its retry ceiling (max_attempts) and is moved to dead-letter state.
	JobDead JobStatus = "dead"
)

// JobPriority levels determine worker queue partitioning:
// - Priority 0: Interactive tasks that directly impact user response latency.
// - Priority 1: Background processing that can happen asynchronously.
// - Priority 2: Periodic cleanup and maintenance jobs.
const (
	JobPriorityInteractive = 0 // Latency-critical: ASR transcription, live answer evaluation
	JobPriorityBackground  = 1 // Asynchronous: Note parsing, question synthesis
	JobPriorityMaintenance = 2 // Periodic: Janitor sweeps, database backups, audio purging
)

// FlagReason categorizes user-reported problems with generated questions, audio, or grading.
type FlagReason string

const (
	// FlagBadQuestion: Question prompt was ambiguous, ungrammatical, or misleading.
	FlagBadQuestion FlagReason = "bad_question"

	// FlagWrongEvaluation: LLM judge misgraded a correct oral response.
	FlagWrongEvaluation FlagReason = "wrong_evaluation"

	// FlagBadASR: Speech recognizer hallucinated or significantly mis-transcribed spoken words.
	FlagBadASR FlagReason = "bad_asr"

	// FlagConceptIncorrect: Extracted concept statement contains factual errors.
	FlagConceptIncorrect FlagReason = "concept_incorrect"

	// FlagOther: Uncategorized learner feedback.
	FlagOther FlagReason = "other"
)

// FlagStatus tracks the administrative lifecycle of a user-submitted flag.
type FlagStatus string

const (
	// FlagOpen: Newly submitted flag awaiting review or automatic re-evaluation.
	FlagOpen FlagStatus = "open"

	// FlagResolved: Flag addressed (e.g. question regenerated or note updated).
	FlagResolved FlagStatus = "resolved"

	// FlagDismissed: Investigated and deemed non-actionable.
	FlagDismissed FlagStatus = "dismissed"
)

// EmptyQueueReason describes why a question could not be served when querying the practice queue.
type EmptyQueueReason string

const (
	// ReasonAllCaughtUp: No concepts are currently due for review.
	ReasonAllCaughtUp EmptyQueueReason = "all_caught_up"

	// ReasonNoEnrolledNotes: The vault contains no active enrolled notes.
	ReasonNoEnrolledNotes EmptyQueueReason = "no_enrolled_notes"

	// ReasonExtractionInProgress: Enrolled notes are still being processed by background LLM workers.
	ReasonExtractionInProgress EmptyQueueReason = "extraction_in_progress"

	// ReasonCooldown: All candidate concepts are in a temporary cooldown window following recent review.
	ReasonCooldown EmptyQueueReason = "cooldown"
)

// Milliseconds represents a Unix timestamp in milliseconds UTC.
type Milliseconds int64

// ToTime converts Unix milliseconds into a time.Time struct in UTC.
func (ms Milliseconds) ToTime() time.Time {
	return time.UnixMilli(int64(ms)).UTC()
}

// TimeToMillis converts a time.Time struct into Unix milliseconds UTC.
func TimeToMillis(t time.Time) Milliseconds {
	return Milliseconds(t.UTC().UnixMilli())
}
