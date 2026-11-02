package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
)

const DefaultMaxBytes int64 = 32 << 20

var ErrAudioTooLarge = errors.New("audio payload too large")

var (
	// ErrEmptyAudio is returned when submitted audio contains zero bytes.
	ErrEmptyAudio = errors.New("empty audio data")

	// ErrAudioTooLong is returned when submitted audio exceeds the maximum duration ceiling.
	ErrAudioTooLong = errors.New("audio exceeds maximum allowed duration")

	// ErrUnsupportedAudioFormat is returned when audio data cannot be decoded as WAV or transcoded.
	ErrUnsupportedAudioFormat = errors.New("unsupported audio format")
)

// DefaultMaxDurationMS is 5 minutes (300,000 ms).
const DefaultMaxDurationMS = 300000

// Processor converts arbitrary audio streams into 16 kHz mono float32 conditioned PCM.
type Processor interface {
	// Process decodes, resamples, bounds checks, and conditions incoming audio from rawBytes or reader.
	Process(ctx context.Context, rawBytes []byte, reader io.Reader, ffmpegPath string) (samples []float32, durationMS int, err error)
}

// StandardProcessor implements Processor using native WAV decoding with FFmpeg fallback.
type StandardProcessor struct {
	TargetSampleRate int
	MaxDurationMS    int
}

// NewStandardProcessor creates a StandardProcessor configured for 16 kHz audio.
func NewStandardProcessor() *StandardProcessor {
	return &StandardProcessor{
		TargetSampleRate: 16000,
		MaxDurationMS:    DefaultMaxDurationMS,
	}
}

// Process decodes, resamples, bounds checks, and conditions the incoming audio.
func (p *StandardProcessor) Process(ctx context.Context, rawBytes []byte, reader io.Reader, ffmpegPath string) ([]float32, int, error) {
	if len(rawBytes) == 0 && reader != nil {
		var err error
		rawBytes, err = io.ReadAll(io.LimitReader(reader, DefaultMaxBytes+1))
		if err != nil {
			return nil, 0, fmt.Errorf("reading audio stream: %w", err)
		}
	}

	if int64(len(rawBytes)) > DefaultMaxBytes {
		return nil, 0, ErrAudioTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if len(rawBytes) == 0 {
		return nil, 0, ErrEmptyAudio
	}

	targetRate := p.TargetSampleRate
	if targetRate <= 0 {
		targetRate = 16000
	}
	maxDur := p.MaxDurationMS
	if maxDur <= 0 {
		maxDur = DefaultMaxDurationMS
	}

	// 1. Decode WAV or fallback to FFmpeg
	samples, sampleRate, err := DecodeWAV(bytes.NewReader(rawBytes))
	if err != nil {
		if errors.Is(err, ErrAudioTooLong) || errors.Is(err, ErrAudioTooLarge) {
			return nil, 0, err
		}
		if IsFFmpegAvailable(ffmpegPath) {
			samples, err = DecodeWithFFmpeg(ctx, ffmpegPath, bytes.NewReader(rawBytes))
			if err != nil {
				if errors.Is(err, ErrAudioTooLong) || errors.Is(err, ErrAudioTooLarge) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return nil, 0, err
				}
				return nil, 0, fmt.Errorf("%w: ffmpeg decode failed: %v", ErrUnsupportedAudioFormat, err)
			}
			sampleRate = targetRate
		} else {
			return nil, 0, fmt.Errorf("%w: %v", ErrUnsupportedAudioFormat, err)
		}
	} else if sampleRate != targetRate {
		if sampleRate <= 0 || int64(len(samples))*1000 > int64(maxDur)*int64(sampleRate) {
			return nil, 0, ErrAudioTooLong
		}
		samples, err = Resample(samples, sampleRate, targetRate)
		if err != nil {
			return nil, 0, fmt.Errorf("resampling audio: %w", err)
		}
	}

	// 2. Validate duration bounds
	durationMS := int(float64(len(samples)) / float64(targetRate) * 1000.0)
	if durationMS > maxDur {
		return nil, 0, ErrAudioTooLong
	}

	// 3. Apply conditioning: DC offset removal and peak normalization
	conditioned := Condition(samples, targetRate)

	return conditioned, durationMS, nil
}
