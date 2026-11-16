// Package system manages persistence for durable background jobs and user dispute flags.
package system

// Job represents an asynchronous, durable background task in PostgreSQL.
type Job struct {
	AIConfiguration string  `json:"ai_configuration,omitempty"`
	NeuronCeiling   int64   `json:"neuron_ceiling"`
	TaskVersion     string  `json:"task_version"`
	BillingExempt   bool    `gorm:"serializer:flag" json:"-"`
	TenantID      string  `json:"-"`
	TariffVersion string  `json:"tariff_version"`
	HoldID        string  `json:"hold_id,omitempty"`
	BlockedReason string  `json:"blocked_reason,omitempty"`
	ID            string  `json:"id"`
	LeaseOwner    string  `json:"lease_owner"`
	ClaimToken    string  `json:"claim_token"`
	TraceParent   string  `json:"trace_parent"`
	TraceState    string  `json:"trace_state"`
	Kind          string  `json:"kind"`
	Priority      int     `json:"priority"`
	Payload       []byte  `json:"payload"`
	DedupeKey     *string `json:"dedupe_key"`
	Status        string  `json:"status"`
	Attempts      int     `json:"attempts"`
	MaxAttempts   int     `json:"max_attempts"`
	MaxRevivals   int     `json:"max_revivals"`
	RunAfter      int64   `json:"run_after"`
	LeaseUntil    int64   `json:"lease_until"`
	LastError     *string `json:"last_error"`
	CreatedAt     int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	UpdatedAt     int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"`
}

// FlaggedItem tracks user-reported problems regarding generated questions, grading, or transcription.
type FlaggedItem struct {
	ID                string  `json:"id"`
	AttemptID         *string `json:"attempt_id"`
	ConceptID         *string `json:"concept_id"`
	QuestionVersionID *string `json:"question_version_id"`
	Reason            string  `json:"reason"`
	Note              *string `json:"note"`
	Status            string  `json:"status"`
	CreatedAt         int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	ResolvedAt        *int64  `json:"resolved_at"`
}
