// Package taskmodels defines shared data models and schemas for LLM tasks in services/core.
package learning

import (
	"encoding/json"
)

// KeyTerm represents a key terminology phrase and its spoken/written aliases.
type KeyTerm struct {
	Term    string   `json:"term"`    // Canonical terminology phrase (e.g., "photosynthesis")
	Aliases []string `json:"aliases"` // Alternative pronunciations or synonyms
}

// UnmarshalJSON supports unmarshaling from either a scalar string ("ATP") or an object ({"term": "ATP"}).
func (kt *KeyTerm) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		kt.Term = s
		kt.Aliases = nil
		return nil
	}
	type plain KeyTerm
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*kt = KeyTerm(p)
	return nil
}

// AnchorQuote represents a verbatim quote anchoring a concept to a source markdown heading.
type AnchorQuote struct {
	HeadingPath []string `json:"heading_path"` // Hierarchical heading path in the note (e.g. ["Biology", "Cell Energy"])
	Quote       string   `json:"quote"`        // Verbatim quote (<= 200 chars) appearing in source text
}

// UnmarshalJSON supports unmarshaling from either a scalar string ("quote text") or an object.
func (aq *AnchorQuote) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		aq.Quote = s
		aq.HeadingPath = nil
		return nil
	}
	type plain AnchorQuote
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*aq = AnchorQuote(p)
	return nil
}

// ExtractedConcept represents an atomic learning element emitted by LLM extraction.
type ExtractedConcept struct {
	MatchKey   *string       `json:"match_key"`  // Matched existing concept key for reconciliation, or null
	Key        string        `json:"key"`        // Unique slug key for the concept
	Title      string        `json:"title"`      // Concise title
	Statement  string        `json:"statement"`  // Standalone fact/rule statement (<= 60 words, no relative refs)
	Kind       string        `json:"kind"`       // "definition", "mechanism", "rule", "fact"
	Importance string        `json:"importance"` // "core", "supporting", "detail"
	KeyTerms   []KeyTerm     `json:"key_terms"`  // Significant domain terminology
	Anchors    []AnchorQuote `json:"anchors"`    // Source text grounding anchors
}

// SectionInput describes a markdown note section provided for concept extraction.
type SectionInput struct {
	HeadingPath []string `json:"heading_path"` // Hierarchical headings (e.g. ["Biology", "Cell Energy"])
	Content     string   `json:"content"`      // Section body markdown text
}

// ExistingConceptRef provides context on existing concepts for reconciliation.
type ExistingConceptRef struct {
	Key       string `json:"key"`       // Existing concept slug key
	Title     string `json:"title"`     // Existing title
	Statement string `json:"statement"` // Existing statement
}

// ExtractionResponse represents the structured output of the concept extraction task.
type ExtractionResponse struct {
	Model         string             `json:"-"` // Actual provider model, supplied as response metadata.
	Concepts      []ExtractedConcept `json:"concepts"`
	RetiredKeys   []string           `json:"retired_keys"`
	SkippedReason *string            `json:"skipped_reason"`
}

// ConceptContext provides data on a concept for question generation.
type ConceptContext struct {
	Key        string    `json:"key"`        // Concept slug key
	Title      string    `json:"title"`      // Concept title
	Statement  string    `json:"statement"`  // Atomic concept statement
	KeyTerms   []KeyTerm `json:"key_terms"`  // Identified key terms
	Importance string    `json:"importance"` // Core, supporting, or detail
}

// RubricPoint defines a single granular grading criterion for evaluating spoken answers.
type RubricPoint struct {
	ID         string `json:"id"`          // Unique rubric identifier within the question (e.g., "r1", "r2")
	Text       string `json:"text"`        // Concise description of the expected criterion
	Weight     int    `json:"weight"`      // Point weight in [1, 3]
	Required   bool   `json:"required"`    // True if this point is mandatory for a passing grade
	ConceptKey string `json:"concept_key"` // Concept key to which this criterion maps
}

// QuestionResponse is the structured output from the question generation task.
type QuestionResponse struct {
	Model            string        `json:"-"`                  // Actual provider model, supplied as response metadata.
	QType            string        `json:"qtype"`              // Pedagogical type: "explain", "apply", "compare", "troubleshoot"
	QuestionText     string        `json:"question_text"`      // Question text (<= 35 words, speakable, no answer leakage)
	ExpectedAnswer   string        `json:"expected_answer"`    // Canonical reference answer (<= 120 words)
	Rubric           []RubricPoint `json:"rubric"`             // Grading criteria (2-5 points)
	EstAnswerSeconds int           `json:"est_answer_seconds"` // Estimated verbal response duration (20-60s)
}

// JudgeInput packages inputs required for the answer evaluation task.
type JudgeInput struct {
	QuestionText   string            `json:"question_text"`
	ExpectedAnswer string            `json:"expected_answer"`
	Rubric         []RubricPoint     `json:"rubric"`
	SourceExcerpts map[string]string `json:"source_excerpts"`
	Transcript     string            `json:"transcript"`
	KeyTermHints   []string          `json:"key_term_hints"`
}

// PointVerdict is the judge's assessment of a single rubric point.
type PointVerdict struct {
	ID       string `json:"id"`       // Rubric point ID matching RubricPoint.ID
	Verdict  string `json:"verdict"`  // "hit" (full credit), "partial" (half credit), "miss" (no credit)
	Evidence string `json:"evidence"` // Verbatim excerpt quoted from the learner transcript
	Note     string `json:"note"`     // Evaluator rationale explaining the verdict
}

// Contradiction captures a direct factual conflict detected in the learner's response.
type Contradiction struct {
	Kind        string `json:"kind"`        // "source" (contradicts note material) or "self" (self-contradiction)
	RubricID    string `json:"rubric_id"`   // Associated rubric point ID
	Quote       string `json:"quote"`       // Transcript quote exhibiting the contradiction
	Explanation string `json:"explanation"` // Why the statement is factually contradictory
}

// JudgeResponse is the top-level structured output of the answer evaluation task.
type JudgeResponse struct {
	Model             string          `json:"-"`                            // Actual provider model, supplied as response metadata.
	Points            []PointVerdict  `json:"points"`                       // Rubric point verdicts
	Contradictions    []Contradiction `json:"contradictions"`               // Detected factual contradictions
	BeyondSource      []string        `json:"beyond_source,omitempty"`      // Accurate assertions not covered by source note
	MisconceptionTags []string        `json:"misconception_tags,omitempty"` // Diagnostic misconception category tags
	JudgeConfidence   float64         `json:"judge_confidence"`             // Evaluator confidence in [0.0, 1.0]
	FeedbackSpoken    string          `json:"feedback_spoken"`              // Spoken feedback delivered via TTS (<= 60 words)
	NoAnswer          bool            `json:"no_answer"`                    // True if learner gave up, said nothing, or said "I don't know"
}
