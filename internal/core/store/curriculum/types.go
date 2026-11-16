// Package curriculum manages persistence for questions, scoring rubrics, and version associations.
package curriculum

// Question represents a generated question targeting one or more atomic concepts.
type Question struct {
	ID               string `json:"id"`
	VaultID          string `json:"vault_id"`
	PrimaryConceptID string `json:"primary_concept_id"`
	QType            string `gorm:"column:qtype" json:"qtype"`
	Status           string `json:"status"`
	CreatedAt        int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
}

// QuestionVersion represents an immutable revision of a question's text and rubric.
type QuestionVersion struct {
	GenerationMetadata string  `json:"generation_metadata,omitempty"`
	ID                 string  `json:"id"`
	QuestionID         string  `json:"question_id"`
	Version           int     `json:"version"`
	QuestionText      string  `json:"question_text"`
	ExpectedAnswer    string  `json:"expected_answer"`
	Rubric            string  `json:"rubric"`
	ConceptVersionIDs string  `json:"concept_version_ids"`
	EstAnswerSeconds  *int    `json:"est_answer_seconds,omitempty"`
	GenModel          *string `json:"gen_model,omitempty"`
	PromptVersion     *string `json:"prompt_version,omitempty"`
	TimesAsked        int     `json:"times_asked"`
	LastAskedAt       *int64  `json:"last_asked_at,omitempty"`
	CreatedAt         int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
}

// QuestionVersionConcept maps a question version to a tested concept.
type QuestionVersionConcept struct {
	QuestionVersionID string `json:"question_version_id"`
	ConceptID         string `json:"concept_id"`
	ConceptVersionID  string `json:"concept_version_id"`
}
