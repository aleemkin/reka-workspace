package notes

import "time"

const ExtractionQuietPeriod = 10 * time.Second

type NotePatch struct {
	Importance      *string `json:"importance,omitempty"`
	Enrolled        *bool   `json:"enrolled,omitempty"`
	MarkedForReview *bool   `json:"marked_for_review,omitempty"`
	Lifecycle       *string `json:"lifecycle,omitempty"`
}
