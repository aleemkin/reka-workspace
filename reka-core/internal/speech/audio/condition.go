package audio

import "math"

// RemoveDC subtracts the mean signal value across all samples to eliminate DC offset bias.
// DC offsets commonly arise from microphone hardware and sound card ground loops,
// which can distort energy-based VAD classification.
func RemoveDC(samples []float32) {
	if len(samples) == 0 {
		return
	}
	var sum float64
	for _, s := range samples {
		sum += float64(s)
	}
	mean := float32(sum / float64(len(samples)))
	for i := range samples {
		samples[i] -= mean
	}
}

// PeakNormalize scales the peak signal amplitude to 0.95 with a strict gain ceiling of +12 dB (~3.981x).
//
// Safety properties:
//  1. Target headroom: 0.95 (-0.45 dBFS) leaves margin to prevent clipping distortion.
//  2. Bounded gain (+12 dB max): Prevents amplifying quiet room noise or mic hiss up to full scale,
//     which would cause false VAD triggers and Whisper hallucination loops.
//  3. Hard clipping protection: Samples are clamped to [-1.0, +1.0].
func PeakNormalize(samples []float32) {
	if len(samples) == 0 {
		return
	}

	var maxAbs float32
	for _, s := range samples {
		abs := float32(math.Abs(float64(s)))
		if abs > maxAbs {
			maxAbs = abs
		}
	}

	if maxAbs <= 0 {
		return
	}

	target := float32(0.95)
	gain := target / maxAbs

	// Clamp maximum gain to +12 dB (~3.981x)
	maxGain := float32(math.Pow(10, 12.0/20.0))
	if gain > maxGain {
		gain = maxGain
	}

	if gain > 1.0 || maxAbs > 1.0 {
		for i := range samples {
			val := samples[i] * gain
			if val > 1.0 {
				val = 1.0
			} else if val < -1.0 {
				val = -1.0
			}
			samples[i] = val
		}
	}
}

// Condition produces a fresh slice of float32 samples with DC offset removed and peak normalization applied.
func Condition(samples []float32, sampleRate int) []float32 {
	out := make([]float32, len(samples))
	copy(out, samples)
	RemoveDC(out)
	PeakNormalize(out)
	return out
}
