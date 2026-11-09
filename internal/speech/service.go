package speech

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/speech/audio"
)

type Service struct {
	asrEngine ASREngine
}

func NewService(engine ASREngine) *Service {
	return &Service{
		asrEngine: engine,
	}
}

func (s *Service) ProcessAndTranscribe(ctx context.Context, req TranscribeRequest) (result *TranscribeResult, resultErr error) {
	ctx, finish := telemetry.Start(ctx, "asr")
	defer func() { finish(resultErr) }()
	engine := s.asrEngine
	if engine == nil {
		return nil, errors.New("speech provider is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data := req.AudioData

	if len(data) == 0 {
		return nil, ErrEmptyAudio
	}
	if len(data) > audio.MaxBytes {
		return nil, audio.ErrAudioTooLarge
	}
	if _, _, err := audio.Format(data); err != nil {
		return nil, ErrUnsupportedAudioFormat
	}
	transcript, err := engine.Transcribe(ctx, data, TranscribeOpts{Language: req.Language, InitialPrompt: req.InitialPrompt, VAD: true})
	if err != nil {
		return nil, err
	}
	speechMS := -1
	if len(transcript.Segments) > 0 {
		speechMS = 0
	}
	for _, segment := range transcript.Segments {
		if segment.NoSpeechProb < 0.8 {
			speechMS += max(0, segment.EndMS-segment.StartMS)
		}
	}
	if len(transcript.Segments) == 0 && transcript.DurationMS > 0 {
		speechMS = transcript.DurationMS
	}
	return &TranscribeResult{Text: transcript.Text, Language: transcript.Language, DurationMS: transcript.DurationMS, SpeechMS: speechMS, Segments: transcript.Segments, Words: transcript.Words, WordTimingAvailable: transcript.WordTimingAvailable}, nil
}
