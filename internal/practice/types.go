package practice

type QueueLimits struct {
	DueCount int `json:"due_count"`

	MisconceptionCount int `json:"misconception_count"`

	NewCount int `json:"new_count"`

	TotalAvailable int `json:"total_available"`

	CooldownCount int `json:"cooldown_count"`

	ReviewedToday int `json:"reviewed_today"`

	NextDueAtMS int64 `json:"next_due_at,omitempty"`
}

type NextPracticeItemResponse struct {
	NoteID            string      `json:"note_id,omitempty"`
	Done              bool        `json:"done"`
	ScopeConflict     bool        `json:"scope_conflict,omitempty"`
	AttemptID         string      `json:"attempt_id,omitempty"`
	ConceptID         string      `json:"concept_id,omitempty"`
	QuestionVersionID string      `json:"question_version_id,omitempty"`
	QuestionText      string      `json:"question_text,omitempty"`
	ConceptTitle      string      `json:"concept_title,omitempty"`
	NoteTitle         string      `json:"note_title,omitempty"`
	EstAnswerSeconds  int         `json:"est_answer_seconds,omitempty"`
	FeedbackMode      string      `json:"feedback_mode,omitempty"`
	Limits            QueueLimits `json:"limits"`
}
