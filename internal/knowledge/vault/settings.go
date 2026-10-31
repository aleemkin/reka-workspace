package vault

import (
	"fmt"

	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
)

// SettingsPatch specifies partial updates to a vault's configuration settings.
type SettingsPatch struct {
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

// DefaultSettings returns the standard initial configuration settings for a newly created vault.
func DefaultSettings(vaultID string) *vaultdb.VaultSettings {
	return &vaultdb.VaultSettings{
		VaultID:             vaultID,
		DesiredRetention:    0.90,
		NewConceptsPerDay:   10,
		NewEveryNReviews:    3,
		ConceptCooldownMin:  10,
		RelearnDelayMin:     10,
		MaxIntervalDays:     365,
		AllowPracticeAhead:  true,
		DayStartHour:        4,
		Timezone:            "UTC",
		Language:            "auto",
		DefaultFeedbackMode: "deferred",
		FsrsVersion:         "fsrs6",
		FsrsParams:          "",
		Extra:               "{}",
	}
}

// Validate checks whether all populated fields in the patch satisfy domain constraints.
func (patch SettingsPatch) Validate() error {
	if patch.DesiredRetention != nil {
		val := *patch.DesiredRetention
		if val < 0.70 || val > 0.97 {
			return fmt.Errorf("%w: desired_retention must be between 0.70 and 0.97", ErrInvalidSettings)
		}
	}
	if patch.NewConceptsPerDay != nil {
		if *patch.NewConceptsPerDay < 0 {
			return fmt.Errorf("%w: new_concepts_per_day must be >= 0", ErrInvalidSettings)
		}
	}
	if patch.NewEveryNReviews != nil {
		if *patch.NewEveryNReviews < 1 {
			return fmt.Errorf("%w: new_every_n_reviews must be >= 1", ErrInvalidSettings)
		}
	}
	if patch.MaxIntervalDays != nil {
		if *patch.MaxIntervalDays < 1 {
			return fmt.Errorf("%w: max_interval_days must be >= 1", ErrInvalidSettings)
		}
	}
	if patch.DayStartHour != nil {
		if *patch.DayStartHour < 0 || *patch.DayStartHour > 23 {
			return fmt.Errorf("%w: day_start_hour must be between 0 and 23", ErrInvalidSettings)
		}
	}
	if patch.FsrsVersion != nil {
		if *patch.FsrsVersion != "fsrs5" && *patch.FsrsVersion != "fsrs6" {
			return fmt.Errorf("%w: fsrs_version must be 'fsrs5' or 'fsrs6'", ErrInvalidSettings)
		}
	}
	return nil
}

// Apply validates and merges the patch fields into the current VaultSettings record.
func (patch SettingsPatch) Apply(current *vaultdb.VaultSettings) error {
	if err := patch.Validate(); err != nil {
		return err
	}

	if patch.DesiredRetention != nil {
		current.DesiredRetention = *patch.DesiredRetention
	}
	if patch.NewConceptsPerDay != nil {
		current.NewConceptsPerDay = *patch.NewConceptsPerDay
	}
	if patch.NewEveryNReviews != nil {
		current.NewEveryNReviews = *patch.NewEveryNReviews
	}
	if patch.ConceptCooldownMin != nil {
		current.ConceptCooldownMin = *patch.ConceptCooldownMin
	}
	if patch.RelearnDelayMin != nil {
		current.RelearnDelayMin = *patch.RelearnDelayMin
	}
	if patch.MaxIntervalDays != nil {
		current.MaxIntervalDays = *patch.MaxIntervalDays
	}
	if patch.AllowPracticeAhead != nil {
		current.AllowPracticeAhead = *patch.AllowPracticeAhead
	}
	if patch.DayStartHour != nil {
		current.DayStartHour = *patch.DayStartHour
	}
	if patch.Timezone != nil {
		current.Timezone = *patch.Timezone
	}
	if patch.Language != nil {
		current.Language = *patch.Language
	}
	if patch.DefaultFeedbackMode != nil {
		current.DefaultFeedbackMode = *patch.DefaultFeedbackMode
	}
	if patch.FsrsVersion != nil {
		current.FsrsVersion = *patch.FsrsVersion
	}
	if patch.FsrsParams != nil {
		current.FsrsParams = *patch.FsrsParams
	}
	if patch.Extra != nil {
		current.Extra = *patch.Extra
	}
	return nil
}
