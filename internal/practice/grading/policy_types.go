// Package evaluation defines the core scoring, grading, and rubric evaluation types.
package grading

import "github.com/aleemkin/reka/internal/model"

// JudgeOutput holds the raw structured evaluation received from an LLM judge task.
type JudgeOutput struct {
	// Points contains individual verdicts and evidence quotes for each rubric criterion.
	Points []PointResult
	// Contradictions lists any detected conflicts with source knowledge or self-contradictions.
	Contradictions []Contradiction
	// BeyondSource records claims made by the learner that are true but outside the note's scope.
	BeyondSource []string
	// MisconductTags flags bad behavior such as overconfident errors or prompt injections.
	MisconductTags []string
	// JudgeConfidence represents the LLM grader's subjective confidence score in [0.0, 1.0].
	JudgeConfidence float64
	// FeedbackSpoken is a brief, conversational spoken explanation for TTS playback.
	FeedbackSpoken string
	// NoAnswer indicates the learner was silent, gave up, or asked for the question again.
	NoAnswer bool
}

// PolicyConfig defines threshold percentages and sensitivity boundaries for grading.
type PolicyConfig struct {
	// CorrectMinCoverage is the weighted rubric coverage threshold to achieve 'correct' (e.g. 0.85).
	CorrectMinCoverage float64
	// PartialMinCoverage is the threshold for 'partially_correct' (e.g. 0.35). Below this is 'incorrect'.
	PartialMinCoverage float64
	// BorderlineWindow is the proximity delta triggering manual review flags (e.g. 0.05).
	BorderlineWindow float64
	// NeedsReviewJudgeConfidence triggers a review flag if judge confidence falls below this (e.g. 0.60).
	NeedsReviewJudgeConfidence float64
}

// DefaultPolicyConfig returns the production standard grading thresholds.
func DefaultPolicyConfig() PolicyConfig {
	return PolicyConfig{
		CorrectMinCoverage:         0.85,
		PartialMinCoverage:         0.35,
		BorderlineWindow:           0.05,
		NeedsReviewJudgeConfidence: 0.60,
	}
}

// EvaluationResult represents the final, deterministic evaluation outcome after policy validation.
type EvaluationResult struct {
	// Overall is the final grading category (correct, partially_correct, incorrect, no_answer).
	Overall model.Overall
	// Coverage is the achieved fraction of total weighted rubric credit in [0.0, 1.0].
	Coverage float64
	// Rating is the FSRS rating mapped from performance (Again=1, Hard=2, Good=3, Easy=4).
	Rating model.Rating
	// RatingSource specifies whether the rating was computed by policy or manual teacher override.
	RatingSource model.RatingSource
	// ContradictionKind indicates whether a source or self contradiction was validated.
	ContradictionKind model.ContradictionKind
	// MisconductTags contains behavioral tags for analytics.
	MisconductTags []string
	// NeedsReview indicates the attempt warrants human inspection or secondary grading.
	NeedsReview bool
	// NeedsReviewReason gives the trigger reason for review (e.g., borderline_coverage).
	NeedsReviewReason string
	// Points lists the validated individual rubric results.
	Points []PointResult
	// Contradictions lists verified contradiction instances.
	Contradictions []Contradiction
	// FeedbackSpoken contains conversational feedback suitable for spoken read-aloud.
	FeedbackSpoken string
}
