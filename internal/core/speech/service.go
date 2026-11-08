package speech

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// Service provides a high-level facade for speech transcription, acoustic conditioning,
// and pronunciation-tolerant NLP verification.
type Service struct {
	pipeline  *Pipeline
	asrEngine asr.ASREngine
}

// NewService creates a new Speech Service backed by the provided ASREngine.
func NewService(engine asr.ASREngine) *Service {
	return &Service{
		pipeline:  NewPipeline(engine),
		asrEngine: engine,
	}
}

// Ping checks whether the underlying ASR engine is accessible and healthy.
func (s *Service) Ping(ctx context.Context) error {
	if s.asrEngine == nil {
		return errors.New("asr engine not configured")
	}
	return s.asrEngine.Ping(ctx)
}

// ProcessAndTranscribe handles decoding, conditioning, VAD, and speech-to-text inference.
func (s *Service) ProcessAndTranscribe(ctx context.Context, req TranscribeRequest) (result *TranscribeResult, resultErr error) {
	ctx, finish := telemetry.Start(ctx, "asr")
	defer func() { finish(resultErr) }()
	if s.pipeline == nil {
		return nil, errors.New("speech pipeline uninitialized")
	}
	return s.pipeline.Execute(ctx, req)
}
