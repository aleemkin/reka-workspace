// Package evaluation provides rubric criterion definitions and point verdict models.
package grading

import "github.com/aleemkin/reka/internal/model"

// RubricPoint defines an atomic testing criterion attached to a question version.
type RubricPoint struct {
	// ID is the unique identifier for this point within the question rubric (e.g. "r1").
	ID string
	// Text is the descriptive statement of what the learner's answer must demonstrate.
	Text string
	// Weight is the relative point importance (typically 1 to 3).
	Weight float64
	// Required indicates that missing this point caps the overall score to partially_correct or incorrect.
	Required bool
	// ConceptKey identifies the concept whose source statement supports this point.
	ConceptKey string
}

// PointResult records the evaluation verdict and verbatim quote evidence for a single rubric point.
type PointResult struct {
	// ID matches the corresponding RubricPoint.ID.
	ID string
	// Verdict is the assessment verdict (hit, partial, or miss).
	Verdict model.Verdict
	// Evidence is the verbatim excerpt from the transcript that justified a hit or partial.
	Evidence string
	// Note provides explanation or rationale for the verdict.
	Note string
}

// Contradiction records an explicit factual conflict identified in the learner's speech.
type Contradiction struct {
	// Kind classifies the contradiction as source (conflicts with note) or self (internal inconsistency).
	Kind model.ContradictionKind
	// RubricID identifies the affected rubric point.
	RubricID string
	// Quote is the excerpt from the learner's transcript containing the contradiction.
	Quote string
	// Explanation clarifies why the claim is incompatible.
	Explanation string
}
