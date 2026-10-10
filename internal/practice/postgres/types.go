package postgres

type CandidateRow struct {
	ConceptID           string  `json:"concept_id"`
	NoteID              string  `json:"note_id"`
	Position            int     `json:"position"`
	Stability           float64 `json:"stability"`
	Difficulty          float64 `json:"difficulty"`
	DueAtMS             int64   `gorm:"column:due_at" json:"due_at"`
	LastReviewedAtMS    int64   `gorm:"column:last_reviewed_at" json:"last_reviewed_at"`
	Reps                int     `json:"reps"`
	State               string  `json:"state"`
	ActiveMisconception bool    `gorm:"serializer:flag" json:"active_misconception"`
	Importance          string  `json:"importance"`
	MarkedForReview     bool    `json:"marked_for_review"`
	ConceptVersionID    string  `json:"concept_version_id"`
	Title               string  `json:"title"`
	Statement           string  `json:"statement"`
	KeyTermsJSON        string  `gorm:"column:key_terms" json:"key_terms"`
	AnchorsJSON         string  `gorm:"column:anchors" json:"anchors"`
	NoteTitle           string  `json:"note_title"`
	NotePath            string  `json:"note_path"`
	InCooldown          bool    `json:"in_cooldown"`
}

type CandidateFilter struct {
	ConceptID  string
	VaultID    string
	NoteIDs    []string
	NowMS      int64
	CooldownMS int64
}

type Attempt struct {
	ID                  string  `json:"id"`
	VaultID             string  `json:"vault_id"`
	ConceptID           string  `json:"concept_id"`
	QuestionVersionID   string  `json:"question_version_id"`
	NoteID              string  `json:"note_id"`
	InputMode           string  `json:"input_mode"`
	FeedbackMode        string  `json:"feedback_mode"`
	PipelineState       string  `json:"pipeline_state"`
	Rev                 int     `json:"rev"`
	Takes               int     `json:"takes"`
	FinalTake           *int    `json:"final_take,omitempty"`
	Transcript          *string `json:"transcript,omitempty"`
	ASRMeta             *string `json:"asr_meta,omitempty"`
	SpeechMeta          *string `json:"speech_meta,omitempty"`
	Error               *string `json:"error,omitempty"`
	IdempotencyKey      *string `json:"idempotency_key,omitempty"`
	RecordingKey        *string `json:"-"`
	RecordingDigest     *string `json:"-"`
	RecordingSize       *int64  `json:"-"`
	RecordingExpiresAt  *int64  `json:"-"`
	RecordingETag       *string `gorm:"column:recording_etag" json:"-"`
	RecordingDispatches int     `json:"-"`
	CreatedAt           int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	SubmittedAt         *int64  `json:"submitted_at,omitempty"`
	TranscribedAt       *int64  `json:"transcribed_at,omitempty"`
	EvaluatedAt         *int64  `json:"evaluated_at,omitempty"`
}

type AttemptTake struct {
	AttemptID  string  `json:"attempt_id"`
	TakeNo     int     `json:"take_no"`
	AudioPath  *string `json:"audio_path,omitempty"`
	AudioBytes *int    `json:"audio_bytes,omitempty"`
	DurationMS *int    `json:"duration_ms,omitempty"`
	Transcript *string `json:"transcript,omitempty"`
	ASRMeta    *string `json:"asr_meta,omitempty"`
	CreatedAt  int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
}

type Evaluation struct {
	GenerationMetadata string  `json:"generation_metadata,omitempty"`
	ID                 string  `json:"id"`
	AttemptID          string  `json:"attempt_id"`
	Version            int     `json:"version"`
	IsCurrent          bool    `gorm:"serializer:flag" json:"is_current"`
	Overall            string  `json:"overall"`
	Coverage           float64 `json:"coverage"`
	Rating             int     `json:"rating"`
	RatingSource       string  `json:"rating_source"`
	ContradictionKind  string  `json:"contradiction_kind"`
	MisconceptionTags  string  `json:"misconception_tags"`
	Explanation        string  `json:"explanation"`
	FeedbackSpoken     *string `json:"feedback_spoken,omitempty"`
	Detail             string  `json:"detail"`
	NeedsReview        bool    `gorm:"serializer:flag" json:"needs_review"`
	NeedsReviewReason  *string `json:"needs_review_reason,omitempty"`
	Model              *string `json:"model,omitempty"`
	PromptVersion      *string `json:"prompt_version,omitempty"`
	Usage              *string `json:"usage,omitempty"`
	CreatedAt          int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
}

type ConceptResult struct {
	ID                string  `json:"id"`
	EvaluationID      string  `json:"evaluation_id"`
	AttemptID         string  `json:"attempt_id"`
	ConceptID         string  `json:"concept_id"`
	ConceptVersionID  string  `json:"concept_version_id"`
	Overall           string  `json:"overall"`
	Coverage          float64 `json:"coverage"`
	Rating            int     `json:"rating"`
	PointsHit         string  `json:"points_hit"`
	PointsMissed      string  `json:"points_missed"`
	ContradictionKind string  `json:"contradiction_kind"`
	ReviewLogID       *string `json:"review_log_id,omitempty"`
}

type ReviewLog struct {
	ID               string   `json:"id"`
	ConceptID        string   `json:"concept_id"`
	AttemptID        *string  `json:"attempt_id,omitempty"`
	Rating           int      `json:"rating"`
	Source           string   `json:"source"`
	ReviewedAt       int64    `json:"reviewed_at"`
	ElapsedDays      float64  `json:"elapsed_days"`
	StateBefore      string   `json:"state_before"`
	StabilityBefore  float64  `json:"stability_before"`
	DifficultyBefore float64  `json:"difficulty_before"`
	Retrievability   *float64 `json:"retrievability,omitempty"`
	StabilityAfter   float64  `json:"stability_after"`
	DifficultyAfter  float64  `json:"difficulty_after"`
	IntervalDays     float64  `json:"interval_days"`
	ParamsVersion    string   `json:"params_version"`
	VoidedAt         *int64   `json:"voided_at,omitempty"`
}

type PracticeHistoryEntry struct {
	ReviewLogID    string  `json:"review_log_id"`
	AttemptID      *string `json:"attempt_id,omitempty"`
	ConceptID      string  `json:"concept_id"`
	ConceptTitle   string  `json:"concept_title"`
	NoteID         string  `json:"note_id"`
	NoteTitle      string  `json:"note_title"`
	QuestionText   string  `json:"question_text"`
	QType          string  `gorm:"column:qtype" json:"qtype"`
	Rating         int     `json:"rating"`
	StateBefore    string  `json:"state_before"`
	StabilityAfter float64 `json:"stability_after"`
	IntervalDays   float64 `json:"interval_days"`
	ReviewedAt     int64   `json:"reviewed_at"`
}

type PracticeHistoryFilter struct {
	VaultID string
	Since   int64
	Until   int64
	Limit   int
}

type DailyForecast struct {
	Date     string `json:"date"`
	DueCount int    `json:"due_count"`
}

type StrugglingConcept struct {
	ConceptID    string  `json:"concept_id"`
	ConceptTitle string  `json:"concept_title"`
	NoteTitle    string  `json:"note_title"`
	Lapses       int     `json:"lapses"`
	Stability    float64 `json:"stability"`
}

type VaultAnalytics struct {
	VaultID               string              `json:"vault_id"`
	TotalReviews          int                 `json:"total_reviews"`
	PassedReviews         int                 `json:"passed_reviews"`
	RetentionRate         float64             `json:"retention_rate"`
	ReviewsToday          int                 `json:"reviews_today"`
	StreakDays            int                 `json:"streak_days"`
	AvgStabilityDays      float64             `json:"avg_stability_days"`
	VolatileCount         int                 `json:"volatile_count"`
	ConsolidatingCount    int                 `json:"consolidating_count"`
	CrystallizedCount     int                 `json:"crystallized_count"`
	MisconceptionsCount   int                 `json:"misconceptions_count"`
	Forecast7D            []DailyForecast     `gorm:"-" json:"forecast_7d"`
	TopStrugglingConcepts []StrugglingConcept `gorm:"-" json:"top_struggling_concepts"`
}
