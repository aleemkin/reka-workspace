package postgres

type Vault struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id,omitempty"`
	Name      string `json:"name"`
	CreatedAt int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
}

type VaultSettings struct {
	VaultID             string  `json:"vault_id"`
	DesiredRetention    float64 `json:"desired_retention"`
	NewConceptsPerDay   int     `json:"new_concepts_per_day"`
	NewEveryNReviews    int     `json:"new_every_n_reviews"`
	ConceptCooldownMin  int     `json:"concept_cooldown_min"`
	RelearnDelayMin     int     `json:"relearn_delay_min"`
	MaxIntervalDays     int     `json:"max_interval_days"`
	AllowPracticeAhead  bool    `gorm:"serializer:flag" json:"allow_practice_ahead"`
	DayStartHour        int     `json:"day_start_hour"`
	Timezone            string  `json:"timezone"`
	Language            string  `json:"language"`
	DefaultFeedbackMode string  `json:"default_feedback_mode"`
	FsrsVersion         string  `json:"fsrs_version"`
	FsrsParams          string  `json:"fsrs_params"`
	Extra               string  `json:"extra"`
}
