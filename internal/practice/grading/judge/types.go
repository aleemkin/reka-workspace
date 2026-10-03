package judge

import "github.com/aleemkin/reka/internal/knowledge/learning/content"

type Input struct {
	QuestionText   string                `json:"question_text"`
	ExpectedAnswer string                `json:"expected_answer"`
	Rubric         []content.RubricPoint `json:"rubric"`
	SourceExcerpts map[string]string     `json:"source_excerpts"`
	Transcript     string                `json:"transcript"`
	KeyTermHints   []string              `json:"key_term_hints"`
}

type PointVerdict struct {
	ID       string `json:"id"`
	Verdict  string `json:"verdict"`
	Evidence string `json:"evidence"`
	Note     string `json:"note"`
}

type Contradiction struct {
	Kind        string `json:"kind"`
	RubricID    string `json:"rubric_id"`
	Quote       string `json:"quote"`
	Explanation string `json:"explanation"`
}

type Response struct {
	Generation        content.GenerationMetadata `json:"-"`
	Model             string                     `json:"-"`
	Points            []PointVerdict             `json:"points"`
	Contradictions    []Contradiction            `json:"contradictions"`
	BeyondSource      []string                   `json:"beyond_source,omitempty"`
	MisconceptionTags []string                   `json:"misconception_tags,omitempty"`
	JudgeConfidence   float64                    `json:"judge_confidence"`
	FeedbackSpoken    string                     `json:"feedback_spoken"`
	NoAnswer          bool                       `json:"no_answer"`
}
