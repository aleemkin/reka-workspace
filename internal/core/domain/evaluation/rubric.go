package evaluation

import "github.com/aleemkin/reka/internal/core/domain/model"

// RubricPoint defines an atomic grading criterion attached to a question version.
//
// In Reka, questions are accompanied by 2 to 5 rubric points.
// Each point targets a specific aspect of knowledge or understanding.
// Points are weighted (typically 1.0 to 3.0), and certain points can be marked
// as "Required", meaning a learner cannot pass the question if they omit it.
type RubricPoint struct {
	ID         string  // Unique rubric point identifier (e.g. "r1", "r2")
	Text       string  // Description of what the learner must explain or mention
	Weight     float64 // Relative credit weight (typically 1.0 to 3.0)
	Required   bool    // If true, missing this point blocks an overall "correct" grade
	ConceptKey string  // Associated concept key for credit attribution
}

// PointResult records the evaluation verdict and verbatim evidence for a single rubric point.
type PointResult struct {
	ID       string        // Rubric point ID matching RubricPoint.ID
	Verdict  model.Verdict // "hit" (fully satisfied), "partial" (partially satisfied), "miss" (omitted or incorrect)
	Evidence string        // Verbatim transcript substring cited by the evaluator as proof
	Note     string        // Optional qualitative evaluator observation
}

// Contradiction records a factual or logical contradiction detected in the learner's response.
//
// Types of Contradictions:
//   - "source": The learner's claim contradicts the source material in the note.
//   - "self": The learner made contradictory statements within the same spoken attempt.
type Contradiction struct {
	Kind        model.ContradictionKind // "source" (contradicts note) or "self" (self-contradictory)
	RubricID    string                  // Rubric point related to the contradiction
	Quote       string                  // Verbatim transcript substring containing the contradiction
	Explanation string                  // Explanation of why the statement is factually contradictory
}
