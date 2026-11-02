package speech

import (
	"context"
	"fmt"

	"github.com/aleemkin/reka-core/internal/speech/analysis/hallucination"
	"github.com/aleemkin/reka-core/internal/speech/analysis/keyterms"
	"github.com/aleemkin/reka-core/internal/speech/analysis/metrics"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/speech/audio"
	"github.com/aleemkin/reka-core/internal/speech/audio/vad"
)

// Pipeline manages the 3-stage speech recognition lifecycle:
//  1. Acoustic Ingestion & Conditioning (audio.Processor & vad.Detect)
//  2. ASR Transcription (asr.ASREngine)
//  3. Post-ASR Enrichment (Hallucination detection, Keyterm spotting, Delivery metrics)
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

	metricsIn := metrics.MetricsInput{
		DurationMS:         durationMS,
		SpeechMS:           vadRes.SpeechMS,
		LeadingSilenceMS:   vadRes.LeadingSilenceMS,
		Segments:           vadRes.Segments,
		PromptShownAt:      req.PromptShownAt,
		RecordingStartedAt: req.RecordingStartedAt,
	}

	// Short-circuit gatekeeper: if speech duration < 400ms, skip ASR to save compute/API tokens
	if vadRes.SpeechMS < 400 {
		speechMetrics := metrics.Compute(metricsIn)
		return &TranscribeResult{
			Text:             "",
			Language:         "",
			DurationMS:       durationMS,
			SpeechMS:         vadRes.SpeechMS,
			LeadingSilenceMS: vadRes.LeadingSilenceMS,
			Segments:         nil,
			Words:            nil,
			Metrics:          speechMetrics,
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

	// Stage 3: Post-ASR Enrichment
	// 3a. Hallucination check
	hallucinationRes := hallucination.Check(transcript, vadRes.SpeechMS)
	if hallucinationRes.IsHallucination {
		transcript.Text = ""
	}

	// 3b. Key terms spotting
	var termMatches []keyterms.KeyTermMatch
	if len(req.KeyTerms) > 0 {
		termMatches = keyterms.Spot(transcript, req.KeyTerms)
	}

	// 3c. Compute final speech delivery metrics
	metricsIn.Transcript = transcript
	speechMetrics := metrics.Compute(metricsIn)

	return &TranscribeResult{
		Text:                transcript.Text,
		WordTimingAvailable: transcript.WordTimingAvailable,
		Language:            transcript.Language,
		DurationMS:          durationMS,
		SpeechMS:            vadRes.SpeechMS,
		LeadingSilenceMS:    vadRes.LeadingSilenceMS,
		Segments:            transcript.Segments,
		Words:               transcript.Words,
		Metrics:             speechMetrics,
		Hallucination:       hallucinationRes,
		KeyTerms:            termMatches,
	}, nil
}
