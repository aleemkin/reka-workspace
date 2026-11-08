package evaluation

import "github.com/aleemkin/reka/internal/core/domain/model"

// JudgeOutput holds the structured extraction produced by the semantic parser / LLM judge.
//
// In Reka's architecture, the LLM is NOT permitted to assign final grades or FSRS ratings.
// It acts solely as an evidence extractor and semantic parser: identifying which rubric points
// were mentioned, quoting verbatim proof from the transcript, and noting contradictions.
type JudgeOutput struct {
	Points          []PointResult   // Rubric point verdicts and evidence quotes
	Contradictions  []Contradiction // Detected factual or self-contradictions
	BeyondSource    []string        // Accurate assertions mentioned beyond the scope of the source note
	MisconductTags  []string        // Diagnostic cognitive flags (e.g. "overconfident_error", "confused_entity")
	JudgeConfidence float64         // Model self-assessed confidence [0.0, 1.0]
	FeedbackSpoken  string          // Concise spoken feedback suitable for text-to-speech (<= 60 words)
	NoAnswer        bool            // True if the learner gave up, said nothing, or said "I don't know"
}

// PolicyConfig defines configurable numeric thresholds governing the deterministic evaluation policy.
type PolicyConfig struct {
	// CorrectMinCoverage is the minimum weighted rubric credit required for OverallCorrect (default 0.85 = 85%).
	CorrectMinCoverage float64

	// PartialMinCoverage is the minimum credit required for OverallPartiallyCorrect (default 0.35 = 35%).
	PartialMinCoverage float64

	// BorderlineWindow is the +/- window around thresholds triggering human review (default 0.05 = +/-5%).
	BorderlineWindow float64

	// NeedsReviewJudgeConfidence is the threshold below which low model confidence triggers human review (default 0.60).
	NeedsReviewJudgeConfidence float64
}

// DefaultPolicyConfig returns standard evaluation policy thresholds.
func DefaultPolicyConfig() PolicyConfig {
	return PolicyConfig{
		CorrectMinCoverage:         0.85,
		PartialMinCoverage:         0.35,
		BorderlineWindow:           0.05,
		NeedsReviewJudgeConfidence: 0.60,
	}
}

// EvaluationResult represents the deterministic output of applying the evaluation policy.
// It encapsulates the final calculated grade, weighted coverage, FSRS rating, and review flags.
type EvaluationResult struct {
	Overall           model.Overall           // "correct", "partially_correct", "incorrect", "no_answer"
	Coverage          float64                 // Weighted rubric coverage percentage in [0.0, 1.0]
	Rating            model.Rating            // Discrete FSRS grade: Easy(4), Good(3), Hard(2), Again(1)
	RatingSource      model.RatingSource      // "policy" or "user_override"
	ContradictionKind model.ContradictionKind // Most severe contradiction detected ("source", "self", "none")
	MisconductTags    []string                // Tagged cognitive misconceptions
	NeedsReview       bool                    // True if evaluation is flagged for human inspection
	NeedsReviewReason string                  // Reason explaining why review is requested
	Points            []PointResult           // Rubric point results after anti-hallucination verification
	Contradictions    []Contradiction         // Validated contradictions verified against transcript
	FeedbackSpoken    string                  // Spoken feedback text
}
