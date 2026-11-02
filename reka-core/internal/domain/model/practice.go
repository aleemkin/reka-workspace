package model

// PipelineState represents the formal lifecycle state machine of an answer attempt.
type PipelineState string

const (
	// PipeTranscribed: Speech transcription finished and stored.
	PipeTranscribed PipelineState = "transcribed"

	// PipeEvaluated: Evaluation complete, FSRS memory stability updated, results available.
	PipeEvaluated PipelineState = "evaluated"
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
	// ConfidenceUnsure: Learner has partial recall or feels uncertain (2).
	ConfidenceUnsure Confidence = 2

	// ConfidenceSure: Learner is highly confident in their recall (3).
	ConfidenceSure Confidence = 3
)
