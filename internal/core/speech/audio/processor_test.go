// Package audio provides pure Go audio processing, resampling, and WAV encoding/decoding.
//
// File audio_test.go tests WAV encoding round-trips, sample rate conversion, and signal conditioning.
package audio_test

import (
	"bytes"
	"math"
	"testing"

	"github.com/aleemkin/reka/internal/core/speech/audio"
)

func TestWAV_EncodeDecodeRoundTrip(t *testing.T) {
	// Generate 1 second of 440Hz sine wave @ 16000Hz
	sampleRate := 16000
	numSamples := 16000
	samples := make([]float32, numSamples)
	for i := 0; i < numSamples; i++ {
		tSec := float64(i) / float64(sampleRate)
		samples[i] = float32(0.5 * math.Sin(2.0*math.Pi*440.0*tSec))
	}

	encoded, err := audio.EncodeWAV(samples, sampleRate)
	if err != nil {
		t.Fatalf("EncodeWAV: %v", err)
	}

	decoded, sRate, err := audio.DecodeWAV(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("DecodeWAV: %v", err)
	}

	if sRate != sampleRate {
		t.Errorf("sampleRate = %d, want %d", sRate, sampleRate)
	}
	if len(decoded) != len(samples) {
		t.Errorf("len(decoded) = %d, want %d", len(decoded), len(samples))
	}

	// Verify waveform fidelity within 16-bit quantization error bounds
	for i := 0; i < len(samples); i++ {
		diff := math.Abs(float64(decoded[i] - samples[i]))
		if diff > 0.001 {
			t.Fatalf("sample %d differs by %f: decoded=%f, orig=%f", i, diff, decoded[i], samples[i])
		}
	}
}

func TestResample(t *testing.T) {
	// Downsample 48000 Hz -> 16000 Hz (3:1)
	input := make([]float32, 48000)
	for i := range input {
		input[i] = 0.5
	}

	resampled, err := audio.Resample(input, 48000, 16000)
	if err != nil {
		t.Fatalf("Resample: %v", err)
	}
	if len(resampled) != 16000 {
		t.Errorf("len(resampled) = %d, want 16000", len(resampled))
	}
	if math.Abs(float64(resampled[100]-0.5)) > 0.001 {
		t.Errorf("expected sample ~0.5, got %f", resampled[100])
	}
}

func TestDCAndPeakNormalize(t *testing.T) {
	samples := []float32{0.6, 0.4, 0.8, 0.2} // mean = 0.5
	audio.RemoveDC(samples)

	var sum float64
	for _, s := range samples {
		sum += float64(s)
	}
	if math.Abs(sum) > 1e-6 {
		t.Errorf("DC removal failed, sum = %f", sum)
	}

	// Peak normalize should scale peak amplitude to 0.95
	audio.PeakNormalize(samples)
	var maxAbs float32
	for _, s := range samples {
		abs := float32(math.Abs(float64(s)))
		if abs > maxAbs {
			maxAbs = abs
		}
	}
	if math.Abs(float64(maxAbs-0.95)) > 0.05 {
		t.Errorf("peak = %f, want ~0.95", maxAbs)
	}
}
