package model

// Note represents a markdown note synchronized into a vault.
// In earlier versions of Reka, this was termed a "Card".
type Note struct {
	ID                string         `json:"id"`
	VaultID           string         `json:"vault_id"`
	Path              string         `json:"path"`
	Title             string         `json:"title"`
	Lifecycle         Lifecycle      `json:"lifecycle"`
	Enrolled          bool           `json:"enrolled"`
	KnowledgeState    KnowledgeState `json:"knowledge_state"`
	Importance        Importance     `json:"importance"`
	MarkedForReviewAt *int64         `json:"marked_for_review_at,omitempty"`
	CurrentRevisionID *string        `json:"current_revision_id,omitempty"`
	LastSeenAt        int64          `json:"last_seen_at"`
	UpdatedAt         int64          `json:"updated_at"`
	ArchivedAt        *int64         `json:"archived_at,omitempty"`
}

// Card is a backward-compatible type alias for Note.
type Card = Note

// NoteRevision represents an immutable snapshot of note content at a specific version.
type NoteRevision struct {
	ID              string          `json:"id"`
	NoteID          string          `json:"note_id"`
	RawHash         string          `json:"raw_hash"`
	SemanticHash    string          `json:"semantic_hash"`
	WordCount       int             `json:"word_count"`
	Minhash         []byte          `json:"minhash"`
	Sections        string          `json:"sections"`
	Content         []byte          `json:"content,omitempty"`
	ClientMtime     int64           `json:"client_mtime"`
	ObservedAt      int64           `json:"observed_at"`
	ExtractionState ExtractionState `json:"extraction_state"`
}

// CardRevision is a backward-compatible type alias for NoteRevision.
type CardRevision = NoteRevision

// Concept represents an atomic, testable knowledge element extracted from a note.
type Concept struct {
	ID               string        `json:"id"`
	NoteID           string        `json:"note_id"`
	Key              string        `json:"key"`
	Status           ConceptStatus `json:"status"`
	CurrentVersionID *string       `json:"current_version_id,omitempty"`
	Position         int           `json:"position"`
	CreatedAt        int64         `json:"created_at"`
	UpdatedAt        int64         `json:"updated_at"`
}

// ConceptVersion represents an immutable historical revision of a concept's statement and rubrics.
type ConceptVersion struct {
	ID               string      `json:"id"`
	ConceptID        string      `json:"concept_id"`
	Version          int         `json:"version"`
	Title            string      `json:"title"`
	Statement        string      `json:"statement"`
	Kind             ConceptKind `json:"kind"`
	Importance       Importance  `json:"importance"`
	KeyTerms         []string    `json:"key_terms"`
	Anchors          []string    `json:"anchors"`
	ChangeKind       ChangeKind  `json:"change_kind"`
	SourceRevisionID *string     `json:"source_revision_id,omitempty"`
	CreatedAt        int64       `json:"created_at"`
}

// MemorySchedule models the active FSRS memory consolidation parameters and next review timestamp.
type MemorySchedule struct {
	ConceptID                string  `json:"concept_id"`
	Stability                float64 `json:"stability"`
	Difficulty               float64 `json:"difficulty"`
	DueAt                    int64   `json:"due_at"`
	LastReviewedAt           *int64  `json:"last_reviewed_at,omitempty"`
	Reps                     int     `json:"reps"`
	Lapses                   int     `json:"lapses"`
	State                    State   `json:"state"`
	ActiveMisconception      bool    `json:"active_misconception"`
	MisconceptionClearStreak int     `json:"misconception_clear_streak"`
	UpdatedAt                int64   `json:"updated_at"`
}

// ConceptSchedule is a backward-compatible type alias for MemorySchedule.
type ConceptSchedule = MemorySchedule

// Prompt represents a conversational retrieval question crafted to test concepts.
type Prompt struct {
	ID               string         `json:"id"`
	VaultID          string         `json:"vault_id"`
	PrimaryConceptID string         `json:"primary_concept_id"`
	QuestionType     QuestionType   `json:"question_type"`
	Status           QuestionStatus `json:"status"`
	CreatedAt        int64          `json:"created_at"`
}

// Question is a backward-compatible type alias for Prompt.
type Question = Prompt

// PromptVersion represents an immutable revision of a prompt's text, expected answer, and rubric.
type PromptVersion struct {
	ID                string   `json:"id"`
	PromptID          string   `json:"prompt_id"`
	Version           int      `json:"version"`
	PromptText        string   `json:"prompt_text"`
	ExpectedAnswer    string   `json:"expected_answer"`
	RubricJSON        string   `json:"rubric_json"`
	ConceptVersionIDs []string `json:"concept_version_ids"`
	EstAnswerSeconds  int      `json:"est_answer_seconds"`
	GenModel          string   `json:"gen_model,omitempty"`
	TimesAsked        int      `json:"times_asked"`
	LastAskedAt       *int64   `json:"last_asked_at,omitempty"`
	CreatedAt         int64    `json:"created_at"`
}

// QuestionVersion is a backward-compatible type alias for PromptVersion.
type QuestionVersion = PromptVersion

// OralAttempt models the live execution and state machine of a learner's retrieval attempt.
type OralAttempt struct {
	ID                string        `json:"id"`
	VaultID           string        `json:"vault_id"`
	ConceptID         string        `json:"concept_id"`
	QuestionVersionID string        `json:"question_version_id"`
	NoteID            string        `json:"note_id"`
	InputMode         InputMode     `json:"input_mode"`
	FeedbackMode      FeedbackMode  `json:"feedback_mode"`
	PipelineState     PipelineState `json:"pipeline_state"`
	Rev               int           `json:"rev"`
	Takes             int           `json:"takes"`
	FinalTake         *int          `json:"final_take,omitempty"`
	Transcript        *string       `json:"transcript,omitempty"`
	ASRMeta           *string       `json:"asr_meta,omitempty"`
	SpeechMeta        *string       `json:"speech_meta,omitempty"`
	Error             *string       `json:"error,omitempty"`
	IdempotencyKey    *string       `json:"idempotency_key,omitempty"`
	CreatedAt         int64         `json:"created_at"`
	SubmittedAt       *int64        `json:"submitted_at,omitempty"`
	TranscribedAt     *int64        `json:"transcribed_at,omitempty"`
	EvaluatedAt       *int64        `json:"evaluated_at,omitempty"`
}

// Attempt is a backward-compatible type alias for OralAttempt.
type Attempt = OralAttempt

// AudioTake models an uploaded audio recording take for a review attempt.
type AudioTake struct {
	AttemptID  string  `json:"attempt_id"`
	TakeNo     int     `json:"take_no"`
	AudioPath  string  `json:"audio_path,omitempty"`
	AudioBytes int64   `json:"audio_bytes"`
	DurationMS int     `json:"duration_ms"`
	Transcript *string `json:"transcript,omitempty"`
	ASRMeta    *string `json:"asr_meta,omitempty"`
	CreatedAt  int64   `json:"created_at"`
}

// Evaluation models the LLM Judge's verdict and deterministic FSRS score assignment.
type Evaluation struct {
	ID                string       `json:"id"`
	AttemptID         string       `json:"attempt_id"`
	Version           int          `json:"version"`
	IsCurrent         bool         `json:"is_current"`
	Verdict           string       `json:"verdict"`
	Coverage          float64      `json:"coverage"`
	Rating            Rating       `json:"rating"`
	RatingSource      RatingSource `json:"rating_source"`
	ContradictionKind string       `json:"contradiction_kind"`
	MisconceptionTags []string     `json:"misconception_tags"`
	Explanation       string       `json:"explanation"`
	FeedbackSpoken    *string      `json:"feedback_spoken,omitempty"`
	CreatedAt         int64        `json:"created_at"`
}

// ReviewLog records an immutable spaced repetition repetition for FSRS scheduling and audit replay.
type ReviewLog struct {
	ID               string       `json:"id"`
	ConceptID        string       `json:"concept_id"`
	AttemptID        *string      `json:"attempt_id,omitempty"`
	Rating           Rating       `json:"rating"`
	Source           ReviewSource `json:"source"`
	ReviewedAt       int64        `json:"reviewed_at"`
	ElapsedDays      float64      `json:"elapsed_days"`
	StateBefore      State        `json:"state_before"`
	StabilityBefore  float64      `json:"stability_before"`
	DifficultyBefore float64      `json:"difficulty_before"`
	Retrievability   *float64     `json:"retrievability,omitempty"`
	StabilityAfter   float64      `json:"stability_after"`
	DifficultyAfter  float64      `json:"difficulty_after"`
	IntervalDays     float64      `json:"interval_days"`
	ParamsVersion    string       `json:"params_version"`
	VoidedAt         *int64       `json:"voided_at,omitempty"`
}

// Vault represents a user-managed knowledge repository directory.
type Vault struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

// VaultSettings configures spaced repetition parameters, daily review quotas, and scheduling intervals.
type VaultSettings struct {
	VaultID             string  `json:"vault_id"`
	DesiredRetention    float64 `json:"desired_retention"`
	NewConceptsPerDay   int     `json:"new_concepts_per_day"`
	NewEveryNReviews    int     `json:"new_every_n_reviews"`
	ConceptCooldownMin  int     `json:"concept_cooldown_min"`
	RelearnDelayMin     int     `json:"relearn_delay_min"`
	MaxIntervalDays     int     `json:"max_interval_days"`
	AllowPracticeAhead  bool    `json:"allow_practice_ahead"`
	DayStartHour        int     `json:"day_start_hour"`
	Timezone            string  `json:"timezone"`
	Language            string  `json:"language"`
	DefaultFeedbackMode string  `json:"default_feedback_mode"`
	FSRSVersion         string  `json:"fsrs_version"`
	FSRSParams          *string `json:"fsrs_params,omitempty"`
	Extra               string  `json:"extra"`
}
