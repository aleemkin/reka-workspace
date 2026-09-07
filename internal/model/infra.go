package model

type ReviewSource string

const (
	ReviewAttempt ReviewSource = "attempt"
)

type ExtractionState string

const (
	ExtractionPending ExtractionState = "pending"

	ExtractionDone ExtractionState = "done"

	ExtractionSkipped ExtractionState = "skipped"
)

const JobPriorityBackground = 1
