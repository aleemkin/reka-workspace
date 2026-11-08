// Package speech coordinates speech processing, Voice Activity Detection (VAD), and ASR metrics.
//
// File service_test.go tests the complete speech service workflow from raw audio to verified transcript.
package speech_test

import (
	"context"
	"math"
	"testing"

	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
)

func TestService_ProcessAndTranscribe_Speech(t *testing.T) {
	// Synthesize 1.5s tone audio (speech)
	samples := make([]float32, 24000)
	for i := 4000; i < 20000; i++ {
		tSec := float64(i) / 16000.0
		samples[i] = float32(0.5 * math.Sin(2.0*math.Pi*400.0*tSec))
	}
	wavBytes, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatalf("EncodeWAV: %v", err)
	}

	fakeEngine := &fakes.FakeASREngine{
		FixedTranscript: fakes.MockTranscript("polymorphism is dynamic dispatch"),
	}
	svc := speech.NewService(fakeEngine)

	res, err := svc.ProcessAndTranscribe(context.Background(), speech.TranscribeRequest{
		AudioData: wavBytes,
		Language:  "en",
		KeyTerms: []speech.KeyTerm{
			{Term: "polymorphism"},
		},
	})
	if err != nil {
		t.Fatalf("ProcessAndTranscribe failed: %v", err)
	}

	if res.Text != "polymorphism is dynamic dispatch" {
		t.Errorf("Text = %q, want 'polymorphism is dynamic dispatch'", res.Text)
	}
	if len(res.KeyTerms) != 1 || res.KeyTerms[0].Term != "polymorphism" {
		t.Errorf("expected key term match for polymorphism, got: %+v", res.KeyTerms)
	}
	if res.SpeechMS == 0 {
		t.Error("expected non-zero speech_ms")
	}
}

func TestService_ProcessAndTranscribe_ShortCircuitSilence(t *testing.T) {
	// 1s pure silence
	samples := make([]float32, 16000)
	wavBytes, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatalf("EncodeWAV: %v", err)
	}

	fakeEngine := &fakes.FakeASREngine{
		FixedTranscript: fakes.MockTranscript("should not be called"),
	}
	svc := speech.NewService(fakeEngine)

	res, err := svc.ProcessAndTranscribe(context.Background(), speech.TranscribeRequest{
		AudioData: wavBytes,
	})
	if err != nil {
		t.Fatalf("ProcessAndTranscribe failed: %v", err)
	}

	if res.Text != "" {
		t.Errorf("expected empty text due to short-circuit, got %q", res.Text)
	}
	if fakeEngine.LastPCMLen != 0 {
		t.Errorf("ASR engine was invoked unexpectedly (len=%d)", fakeEngine.LastPCMLen)
	}
}
