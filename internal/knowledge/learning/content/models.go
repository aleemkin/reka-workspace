package content

type KeyTerm struct {
	Term    string   `json:"term"`
	Aliases []string `json:"aliases"`
}

type AnchorQuote struct {
	Quote string `json:"quote"`
}

type ExtractedConcept struct {
	Generation           GenerationMetadata `json:"-"`
	InitialQuestion      *QuestionResponse  `json:"initial_question,omitempty"`
	MissingPrerequisites []string           `json:"missing_prerequisites,omitempty"`
	MatchKey             *string            `json:"match_key"`
	Key                  string             `json:"key"`
	Title                string             `json:"title"`
	Statement            string             `json:"statement"`
	Kind                 string             `json:"kind"`
	Importance           string             `json:"importance"`
	KeyTerms             []KeyTerm          `json:"key_terms"`
	Anchors              []AnchorQuote      `json:"anchors"`
}

type ExistingConceptRef struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Statement string `json:"statement"`
}

type GenerationMetadata struct {
	SelectedModel string `json:"selected_model"`
	Reasoning     string `json:"reasoning"`
	PromptVersion string `json:"prompt_version"`
	ActualModel   string `json:"actual_model"`
}

type ExtractionResponse struct {
	Generation    GenerationMetadata `json:"-"`
	Model         string             `json:"-"`
	Concepts      []ExtractedConcept `json:"concepts"`
	SkippedReason *string            `json:"skipped_reason"`
}

type ConceptContext struct {
	History         []AttemptContext `json:"history,omitempty"`
	RecentQuestions []string         `json:"recent_questions,omitempty"`
	Key             string           `json:"key"`
	Title           string           `json:"title"`
	Statement       string           `json:"statement"`
	KeyTerms        []KeyTerm        `json:"key_terms"`
	Importance      string           `json:"importance"`
}

type RubricPoint struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	Weight     int    `json:"weight"`
	Required   bool   `json:"required"`
	ConceptKey string `json:"concept_key"`
}

type QuestionResponse struct {
	Generation       GenerationMetadata `json:"-"`
	Model            string             `json:"-"`
	QType            string             `json:"qtype"`
	QuestionText     string             `json:"question_text"`
	ExpectedAnswer   string             `json:"expected_answer"`
	Rubric           []RubricPoint      `json:"rubric"`
	EstAnswerSeconds int                `json:"est_answer_seconds"`
}

type AttemptContext struct {
	Question       string `json:"question"`
	Answer         string `json:"answer"`
	ExpectedAnswer string `json:"expected_answer"`
	Verdicts       string `json:"verdicts"`
	Rubric         string `json:"rubric"`
}
