package vad_test

import (
	"math"
	"testing"

	"github.com/aleemkin/reka-core/internal/speech/audio/vad"
)

func TestDetect_Silence(t *testing.T) {
	// 2 seconds of pure silence
	samples := make([]float32, 32000)
	cfg := vad.DefaultConfig()
	res := vad.Detect(samples, cfg)

	if len(res.Segments) != 0 {
		t.Errorf("expected 0 speech segments on silence, got %d", len(res.Segments))
	}
	if res.SpeechMS != 0 {
		t.Errorf("expected 0 speech ms, got %d", res.SpeechMS)
	}
}

func TestDetect_SpeechBurst(t *testing.T) {
	// 3 seconds: 0.5s silence + 1.0s tone (speech) + 1.5s silence
	sampleRate := 16000
	totalSamples := 3 * sampleRate
	samples := make([]float32, totalSamples)

	speechStart := int(0.5 * float64(sampleRate))
	speechEnd := int(1.5 * float64(sampleRate))

	for i := speechStart; i < speechEnd; i++ {
		tSec := float64(i) / float64(sampleRate)
		samples[i] = float32(0.5 * math.Sin(2.0*math.Pi*300.0*tSec))
	}

	cfg := vad.DefaultConfig()
	res := vad.Detect(samples, cfg)

	if len(res.Segments) == 0 {
		t.Fatal("expected at least 1 speech segment, got 0")
	}

	// First segment should start near 500ms
	seg := res.Segments[0]
	if math.Abs(float64(seg.StartMS-500)) > 60 {
		t.Errorf("segment start = %d, expected ~500ms", seg.StartMS)
	}
	// Speech duration should be approximately 1000ms
	if res.SpeechMS < 800 || res.SpeechMS > 1400 {
		t.Errorf("speech_ms = %d, expected ~1000ms", res.SpeechMS)
	}
	// Leading silence should be ~500ms
	if math.Abs(float64(res.LeadingSilenceMS-500)) > 60 {
		t.Errorf("leading silence = %d, expected ~500ms", res.LeadingSilenceMS)
	}
}
