package speech

import (
	"context"
	"fmt"

	"github.com/aleemkin/reka/internal/core/speech/analysis/hallucination"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"github.com/aleemkin/reka/internal/core/speech/audio/vad"
)

// Pipeline manages the 3-stage speech recognition lifecycle:
//  1. Acoustic Ingestion & Conditioning (audio.Processor & vad.Detect)
//  2. ASR Transcription (asr.ASREngine)
//  3. Degenerate/silence transcript checks
type Pipeline struct {
	processor audio.Processor
	vadConfig vad.Config
	asrEngine asr.ASREngine
}

// NewPipeline creates a Pipeline bound to the given ASR engine.
func NewPipeline(engine asr.ASREngine) *Pipeline {
	return &Pipeline{
		processor: audio.NewStandardProcessor(),
		vadConfig: vad.DefaultConfig(),
		asrEngine: engine,
	}
}

// Execute runs the complete 3-stage speech processing workflow on an incoming request.
func (p *Pipeline) Execute(ctx context.Context, req TranscribeRequest) (*TranscribeResult, error) {
	// Stage 1: Decode, resample, condition, and measure voice activity
	samples, durationMS, err := p.processor.Process(ctx, req.AudioData, req.AudioReader, req.FFmpegPath)
	if err != nil {
		return nil, err
	}

	vadRes := vad.Detect(samples, p.vadConfig)

	// Short-circuit gatekeeper: if speech duration < 400ms, skip ASR to save compute/API tokens
	if vadRes.SpeechMS < 400 {
		return &TranscribeResult{
			Text:             "",
			Language:         "",
			DurationMS:       durationMS,
			SpeechMS:         vadRes.SpeechMS,
			LeadingSilenceMS: vadRes.LeadingSilenceMS,
			Segments:         nil,
			Words:            nil,
			Hallucination:    hallucination.Result{IsHallucination: false},
		}, nil
	}

	// Stage 2: ASR Inference
	opts := asr.TranscribeOpts{
		Language:       req.Language,
		InitialPrompt:  req.InitialPrompt,
		WordTimestamps: true,
		VAD:            true,
		Beam:           5,
	}

	transcript, err := p.asrEngine.Transcribe(ctx, samples, opts)
	if err != nil {
		return nil, fmt.Errorf("transcription failed: %w", err)
	}

	// Stage 3: Reject hallucinated silence or degenerate output
	hallucinationRes := hallucination.Check(transcript, vadRes.SpeechMS)
	if hallucinationRes.IsHallucination {
		transcript.Text = ""
	}

	return &TranscribeResult{
		Text:                transcript.Text,
		WordTimingAvailable: transcript.WordTimingAvailable,
		Language:            transcript.Language,
		DurationMS:          durationMS,
		SpeechMS:            vadRes.SpeechMS,
		LeadingSilenceMS:    vadRes.LeadingSilenceMS,
		Segments:            transcript.Segments,
		Words:               transcript.Words,
		Hallucination:       hallucinationRes,
	}, nil
}
