package practice

import storepractice "github.com/aleemkin/reka-core/internal/store/practice"

// QueueLimits represents the exact physical and scheduling boundaries of a vault's practice queue.
type QueueLimits struct {
	// DueCount: Number of overdue concepts whose scheduled review time elapsed (DueAtMS <= nowMS).
	DueCount int `json:"due_count"`

	// MisconceptionCount: Number of concepts where the learner holds an uncorrected mistake.
	MisconceptionCount int `json:"misconception_count"`

	// NewCount: Unstudied new concepts in the vault available for introduction.
	NewCount int `json:"new_count"`

	// TotalAvailable: Total pool of eligible questions that can be served right now (Due + Misconceptions + New).
	TotalAvailable int `json:"total_available"`

	// CooldownCount: Concepts currently suppressed under working-memory cooldown (attempted in last 30 min).
	CooldownCount int `json:"cooldown_count"`

	// ReviewedToday: Total reviews completed by the user since midnight today (local/day start).
	ReviewedToday int `json:"reviewed_today"`

	// NextDueAtMS: Millisecond Unix timestamp of the earliest future concept due date (0 if no future concepts).
	NextDueAtMS int64 `json:"next_due_at,omitempty"`
}

// StartPracticeRequest specifies preferences when initiating a practice review session.
type StartPracticeRequest struct {
	VaultID string   `json:"vault_id"`
	NoteIDs []string `json:"note_ids,omitempty"`
}

// StartPracticeResponse summarizes the practice session and returns live queue bounds.
type StartPracticeResponse struct {
	SessionID string      `json:"session_id"`
	Limits    QueueLimits `json:"limits"`
}

// NextPracticeItemResponse describes the active question served to the user along with real-time limits.
type NextPracticeItemResponse struct {
	Done              bool        `json:"done"`
	PracticeItemID    string      `json:"practice_item_id,omitempty"`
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

// CandidateItem is an alias for storepractice.CandidateRow.
type CandidateItem = storepractice.CandidateRow

// CandidateFilter is an alias for storepractice.CandidateFilter.
type CandidateFilter = storepractice.CandidateFilter
