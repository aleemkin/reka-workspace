// Package curriculum manages persistence for questions, prompts, scoring rubrics, and version associations.
package curriculum

// Question represents a generated question targeting one or more atomic concepts.
type Question struct {
	ID               string `json:"id"`
	VaultID          string `json:"vault_id"`
	PrimaryConceptID string `json:"primary_concept_id"`
	QType            string `json:"qtype"`
	Status           string `json:"status"`
	CreatedAt        int64  `json:"created_at"`
}

// Prompt is the domain-aligned alias for Question.
type Prompt = Question

// QuestionVersion represents an immutable revision of a question's text and rubric.
type QuestionVersion struct {
	ID                string  `json:"id"`
	QuestionID        string  `json:"question_id"`
	Version           int     `json:"version"`
	PromptText        string  `json:"prompt_text"`
	ExpectedAnswer    string  `json:"expected_answer"`
	Rubric            string  `json:"rubric"`
	ConceptVersionIDs string  `json:"concept_version_ids"`
	EstAnswerSeconds  *int    `json:"est_answer_seconds,omitempty"`
	GenModel          *string `json:"gen_model,omitempty"`
	PromptVersion     *string `json:"prompt_version,omitempty"`
	TimesAsked        int     `json:"times_asked"`
	LastAskedAt       *int64  `json:"last_asked_at,omitempty"`
	CreatedAt         int64   `json:"created_at"`
}

// PromptVersion is the domain-aligned alias for QuestionVersion.
type PromptVersion = QuestionVersion

// QuestionVersionConcept maps a question version to a tested concept.
type QuestionVersionConcept struct {
	QuestionVersionID string `json:"question_version_id"`
	ConceptID         string `json:"concept_id"`
	ConceptVersionID  string `json:"concept_version_id"`
}
