package vault

// SettingsPatch holds optional fields for updating vault settings.
type SettingsPatch struct {
	ModelMode           *string  `json:"model_mode,omitempty"`
	DesiredRetention    *float64 `json:"desired_retention,omitempty"`
	NewConceptsPerDay   *int     `json:"new_concepts_per_day,omitempty"`
	NewEveryNReviews    *int     `json:"new_every_n_reviews,omitempty"`
	ConceptCooldownMin  *int     `json:"concept_cooldown_min,omitempty"`
	RelearnDelayMin     *int     `json:"relearn_delay_min,omitempty"`
	MaxIntervalDays     *int     `json:"max_interval_days,omitempty"`
	AllowPracticeAhead  *bool    `json:"allow_practice_ahead,omitempty"`
	DayStartHour        *int     `json:"day_start_hour,omitempty"`
	Timezone            *string  `json:"timezone,omitempty"`
	Language            *string  `json:"language,omitempty"`
	DefaultFeedbackMode *string  `json:"default_feedback_mode,omitempty"`
	FsrsVersion         *string  `json:"fsrs_version,omitempty"`
	FsrsParams          *string  `json:"fsrs_params,omitempty"`
	Extra               *string  `json:"extra,omitempty"`
}
