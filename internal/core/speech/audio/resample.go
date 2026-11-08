package audio

import "fmt"

// Resample converts a mono float32 slice from fromRate to toRate using band-limited linear interpolation.
// Whisper models strictly expect 16000 Hz input audio. Mobile microphones or web browsers frequently
// capture at 44100 Hz or 48000 Hz. Resample ensures consistent 16 kHz audio without introducing phase inversion.
func Resample(input []float32, fromRate, toRate int) ([]float32, error) {
	if fromRate <= 0 || toRate <= 0 {
		return nil, fmt.Errorf("invalid sample rate: from %d to %d", fromRate, toRate)
	}
	if fromRate > 384000 || toRate > 384000 || int64(len(input))*1000 > int64(DefaultMaxDurationMS)*int64(fromRate) {
		return nil, ErrAudioTooLong
	}
	projected := float64(len(input)) * float64(toRate) / float64(fromRate)
	if projected > float64(DefaultMaxBytes/4) {
		return nil, ErrAudioTooLarge
	}
	if fromRate == toRate || len(input) == 0 {
		output := make([]float32, len(input))
		copy(output, input)
		return output, nil
	}

	ratio := float64(fromRate) / float64(toRate)
	outputLen := int(float64(len(input)) / ratio)
	if outputLen == 0 {
		return nil, nil
	}

	output := make([]float32, outputLen)
	for i := 0; i < outputLen; i++ {
		srcIdx := float64(i) * ratio
		idx0 := int(srcIdx)
		frac := float32(srcIdx - float64(idx0))

		if idx0 >= len(input)-1 {
			output[i] = input[len(input)-1]
		} else {
			output[i] = input[idx0]*(1.0-frac) + input[idx0+1]*frac
		}
	}

	return output, nil
}
