package model

type PipelineState string

const (
	PipeTranscribed PipelineState = "transcribed"

	PipeEvaluated PipelineState = "evaluated"
)

type Overall string

const (
	OverallCorrect Overall = "correct"

	OverallPartiallyCorrect Overall = "partially_correct"

	OverallIncorrect Overall = "incorrect"

	OverallNoAnswer Overall = "no_answer"
)

type RatingSource string

const (
	RatingPolicy RatingSource = "policy"
)

type ContradictionKind string

const (
	ContradictionNone ContradictionKind = "none"

	ContradictionSource ContradictionKind = "source"

	ContradictionSelf ContradictionKind = "self"
)

type Verdict string

const (
	VerdictHit Verdict = "hit"

	VerdictPartial Verdict = "partial"

	VerdictMiss Verdict = "miss"
)

type Confidence int

const (
	ConfidenceUnsure Confidence = 2

	ConfidenceSure Confidence = 3
)
