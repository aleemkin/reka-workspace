package metrics_test

import (
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/speech/analysis/metrics"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio/vad"
)

func TestCompute(t *testing.T) {
	promptTime := time.Unix(1000, 0)
	recordTime := time.Unix(1001, 500000000) // 1.5s client delay

	tx := &asr.Transcript{
		Text: "um polymorphism is uh like you know fundamental",
	}

	in := metrics.MetricsInput{
		DurationMS:         5000,
		SpeechMS:           4000,
		LeadingSilenceMS:   300,
		PromptShownAt:      &promptTime,
		RecordingStartedAt: &recordTime,
		Segments: []vad.Segment{
			{StartMS: 300, EndMS: 2000},
			{StartMS: 3500, EndMS: 4800}, // Gap = 1500ms (> 1200ms pause)
		},
		Transcript: tx,
	}

	meta := metrics.Compute(in)

	// Thinking time = 1500ms client + 300ms leading silence = 1800ms
	if meta.ThinkingMS != 1800 {
		t.Errorf("thinking_ms = %d, want 1800", meta.ThinkingMS)
	}

	// 1 pause > 1.2s (1500ms)
	if meta.PauseCount != 1 {
		t.Errorf("pause_count = %d, want 1", meta.PauseCount)
	}
	if meta.LongestPauseMS != 1500 {
		t.Errorf("longest_pause_ms = %d, want 1500", meta.LongestPauseMS)
	}

	// WPM check: 7 words in 4s (4/60 min = 0.0667 min) -> ~105 WPM
	if meta.WPM < 90 || meta.WPM > 120 {
		t.Errorf("wpm = %f, expected ~105", meta.WPM)
	}

	// Filler rate: "um", "uh", "like", "you know" = 4 fillers in 4s -> 4 / (4/60) = 60 fillers/min
	if meta.FillerRate < 50 || meta.FillerRate > 70 {
		t.Errorf("filler_rate = %f, expected ~60", meta.FillerRate)
	}
}
