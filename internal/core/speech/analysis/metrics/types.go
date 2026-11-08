// Package metrics computes speech delivery metrics including words-per-minute (WPM),
// hesitation pauses, thinking time, and filler word rates.
package metrics

import (
	"time"

	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio/vad"
)

// SpeechMeta contains calculated acoustic and speech delivery metrics.
type SpeechMeta struct {
	DurationMS     int     `json:"duration_ms"`
	SpeechMS       int     `json:"speech_ms"`
	WPM            float64 `json:"wpm"`
	PauseCount     int     `json:"pause_count"`
	LongestPauseMS int     `json:"longest_pause_ms"`
	FillerRate     float64 `json:"filler_rate"`
	ThinkingMS     int     `json:"thinking_ms"`
}

// MetricsInput provides acoustic timestamps, VAD segments, and recognized transcription data.
type MetricsInput struct {
	DurationMS         int
	SpeechMS           int
	LeadingSilenceMS   int
	Segments           []vad.Segment
	Transcript         *asr.Transcript
	PromptShownAt      *time.Time
	RecordingStartedAt *time.Time
}
