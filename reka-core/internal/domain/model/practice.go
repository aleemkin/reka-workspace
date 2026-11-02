package model

// QuestionType classifies the cognitive demand and format of a generated practice question.
type QuestionType string

const (
	// QTypeExplain tests foundational knowledge: "Explain how X works in your own words."
	QTypeExplain QuestionType = "explain"

	// QTypeContrast tests discrimination between easily confused concepts: "How does X differ from Y?"
	QTypeContrast QuestionType = "contrast"

	// QTypeScenario tests application of principles to a novel hypothetical case or problem.
	QTypeScenario QuestionType = "scenario"

	// QTypeEdgeCase tests boundary conditions, constraints, exceptions, and failure modes.
	QTypeEdgeCase QuestionType = "edge_case"
)

// QuestionStatus tracks whether a question is currently eligible to be served.
type QuestionStatus string

const (
	// QuestionActive means the question is approved and available in the candidate pool.
	QuestionActive QuestionStatus = "active"

	// QuestionRetired means the question has been superseded by note edits or downvoted by the user.
	QuestionRetired QuestionStatus = "retired"
)

// PracticeItemStatus models the lifecycle of a question served to a learner device.
type PracticeItemStatus string

const (
	// PracticeLeased means the item was served to a device with an active 10-minute lease window.
	PracticeLeased PracticeItemStatus = "leased"

	// PracticeAnswered means the user submitted an oral or typed answer for evaluation.
	PracticeAnswered PracticeItemStatus = "answered"

	// PracticeSkipped means the user opted out of answering (treated as a soft lapse in scheduling).
	PracticeSkipped PracticeItemStatus = "skipped"

	// PracticeExpired means the 10-minute lease expired without an answer; reclaimed by the janitor worker.
	PracticeExpired PracticeItemStatus = "expired"
)

// Bucket categorizes urgency tiers within the practice queue scheduler.
type Bucket string

const (
	// BucketOverdue indicates memory retrievability has fallen substantially below target (Urgency > 1.2).
	BucketOverdue Bucket = "overdue"

	// BucketDue indicates the concept is at or near its scheduled review date (1.0 <= Urgency <= 1.2).
	BucketDue Bucket = "due"

	// BucketNew indicates the concept has never been reviewed before (Reps == 0).
	BucketNew Bucket = "new"

	// BucketWeak indicates struggling concepts or those with active cognitive misconceptions (0.7 <= Urgency < 1.0).
	BucketWeak Bucket = "weak"

	// BucketRemaining indicates concepts scheduled for future dates available for practice-ahead (Urgency < 0.7).
	BucketRemaining Bucket = "remaining"
)

// InputMode defines the input channel used by the learner to answer a prompt.
type InputMode string

const (
	// InputVoice indicates spoken audio recorded on the client and uploaded as a WAV take.
	InputVoice InputMode = "voice"

	// InputText indicates an answer typed manually by the user.
	InputText InputMode = "text"
)

// FeedbackMode controls the pacing, confirmation, and timing of evaluation feedback.
type FeedbackMode string

const (
	// FeedbackImmediate evaluates speech and returns rubric feedback immediately after audio upload.
	FeedbackImmediate FeedbackMode = "immediate"

	// FeedbackConfirm pauses after Whisper transcription, allowing the user to review or edit text before grading.
	FeedbackConfirm FeedbackMode = "confirm"

	// FeedbackDeferred allows rapid-fire practice: audio is queued for background grading while the user moves to the next note.
	FeedbackDeferred FeedbackMode = "deferred"
)

// PipelineState represents the formal lifecycle state machine of an answer attempt.
type PipelineState string

const (
	// PipeAwaitingInput: Lease active; waiting for learner to begin speaking or typing.
	PipeAwaitingInput PipelineState = "awaiting_input"

	// PipeReceived: Audio take received by server; placed in queue for audio conditioning & VAD.
	PipeReceived PipelineState = "received"

	// PipeTranscribing: Whisper ASR worker actively running speech-to-text.
	PipeTranscribing PipelineState = "transcribing"

	// PipeTranscribed: Speech transcription finished and stored.
	PipeTranscribed PipelineState = "transcribed"

	// PipeAwaitingConfirmation: Transcript shown to user awaiting manual confirmation (under 'confirm' mode).
	PipeAwaitingConfirmation PipelineState = "awaiting_confirmation"

	// PipeEvaluating: LLM evaluation worker actively verifying rubric criteria against transcript.
	PipeEvaluating PipelineState = "evaluating"

	// PipeEvaluated: Evaluation complete, FSRS memory stability updated, results available.
	PipeEvaluated PipelineState = "evaluated"

	// PipeFailed: An unrecoverable processing error occurred (e.g. corrupted audio file).
	PipeFailed PipelineState = "failed"

	// PipeCancelled: Attempt abandoned or superseded by user navigation.
	PipeCancelled PipelineState = "cancelled"
)

// Overall represents the high-level pedagogical verdict determined by the deterministic policy layer.
type Overall string

const (
	// OverallCorrect: Rubric coverage >= 85%, no required points missed, no factual contradictions.
	OverallCorrect Overall = "correct"

	// OverallPartiallyCorrect: Rubric coverage 35%-84%, or capped due to non-critical contradiction.
	OverallPartiallyCorrect Overall = "partially_correct"

	// OverallIncorrect: Rubric coverage < 35%, or missed a required core point, or severe contradiction.
	OverallIncorrect Overall = "incorrect"

	// OverallNoAnswer: Spoken audio was silence, background noise (<400ms speech), or "I don't know".
	OverallNoAnswer Overall = "no_answer"
)

// RatingSource indicates whether an attempt's grade was computed automatically or manually overridden.
type RatingSource string

const (
	// RatingPolicy indicates the grade was calculated deterministically by the evaluation policy engine.
	RatingPolicy RatingSource = "policy"

	// RatingOverride indicates the grade was manually adjusted by the learner via the override endpoint.
	RatingOverride RatingSource = "override"
)

// ContradictionKind classifies the origin and severity of factual contradictions detected in an answer.
type ContradictionKind string

const (
	// ContradictionNone indicates no contradictory statements were made.
	ContradictionNone ContradictionKind = "none"

	// ContradictionSource indicates a direct factual contradiction of the source Markdown note.
	ContradictionSource ContradictionKind = "source"

	// ContradictionSelf indicates an internal contradiction within the user's own spoken response.
	ContradictionSelf ContradictionKind = "self"
)

// Verdict represents the LLM judge's discrete assessment of a single rubric criterion point.
type Verdict string

const (
	// VerdictHit: Criterion demonstrated accurately in the response (1.0 credit).
	VerdictHit Verdict = "hit"

	// VerdictPartial: Criterion partially addressed or stated with slight ambiguity (0.5 credit).
	VerdictPartial Verdict = "partial"

	// VerdictMiss: Criterion omitted entirely or stated incorrectly (0.0 credit).
	VerdictMiss Verdict = "miss"
)

// Confidence captures the learner's metacognitive self-assessment before answering.
type Confidence int

const (
	// ConfidenceGuessing: Learner admits to guessing randomly (1).
	ConfidenceGuessing Confidence = 1

	// ConfidenceUnsure: Learner has partial recall or feels uncertain (2).
	ConfidenceUnsure Confidence = 2

	// ConfidenceSure: Learner is highly confident in their recall (3).
	ConfidenceSure Confidence = 3
)

// ConfidencePhase specifies whether confidence was elicited before or after answering.
type ConfidencePhase string

const (
	// ConfidenceBefore: Pre-answer metacognitive judgment (standard practice to avoid hindsight bias).
	ConfidenceBefore ConfidencePhase = "before"

	// ConfidenceAfter: Post-answer retrospective evaluation.
	ConfidenceAfter ConfidencePhase = "after"
)
