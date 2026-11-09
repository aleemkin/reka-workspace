package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/speech/tts"
)

var (
	ErrUnknownVoice         = errors.New("unknown speech voice")
	ErrSpeechNotConfigured  = errors.New("speech service is not configured")
	ErrSpeechUnavailable    = errors.New("speech service unavailable")
	ErrInvalidSpeechContent = errors.New("speech content is empty or too long")
)

// SpeechSettingsStore persists a user's voice preference.
type SpeechSettingsStore interface {
	Voice(ctx context.Context, userID string) (string, error)
	SetVoice(ctx context.Context, userID, voice string) (string, error)
}

// TTSClient requests voice previews and speech synthesis.
type TTSClient interface {
	Preview(ctx context.Context, voice string) (*http.Response, error)
	Synthesize(ctx context.Context, userID, text, voice string) (*http.Response, error)
}

// SpeechService encapsulates business logic for speech settings, previews, and text-to-speech synthesis streaming.
type SpeechService struct {
	voices   SpeechSettingsStore
	practice *practice.Submissions
	client   TTSClient
}

// NewSpeechService constructs a new SpeechService instance.
func NewSpeechService(voices SpeechSettingsStore, practice *practice.Submissions, client TTSClient) *SpeechService {
	return &SpeechService{
		voices:   voices,
		practice: practice,
		client:   client,
	}
}

// HasClient reports whether an external TTS client is configured.
func (s *SpeechService) HasClient() bool {
	return s.client != nil
}

// GetVoice retrieves the configured voice for a user.
func (s *SpeechService) GetVoice(ctx context.Context, userID string) (string, error) {
	if s.voices == nil {
		return "", ErrSpeechNotConfigured
	}
	return s.voices.Voice(ctx, userID)
}

// SetVoice updates the configured voice for a user.
func (s *SpeechService) SetVoice(ctx context.Context, userID, voice string) (string, error) {
	if s.voices == nil {
		return "", ErrSpeechNotConfigured
	}
	if !tts.ValidVoice(voice) {
		return "", ErrUnknownVoice
	}
	return s.voices.SetVoice(ctx, userID, voice)
}

// Preview requests a voice sample preview from the TTS client.
func (s *SpeechService) Preview(ctx context.Context, voice string) (*http.Response, error) {
	if s.client == nil {
		return nil, ErrSpeechNotConfigured
	}
	if !tts.ValidVoice(voice) {
		return nil, ErrUnknownVoice
	}
	return s.client.Preview(ctx, voice)
}

// Revision calculates a deterministic SHA-256 hash representing the audio revision.
func (s *SpeechService) Revision(voice, text string) string {
	sum := sha256.Sum256([]byte(tts.ModelVersion + "\x00" + voice + "\x00" + text))
	return hex.EncodeToString(sum[:])
}

// Text retrieves and validates speech text for an attempt and content kind.
func (s *SpeechService) Text(ctx context.Context, attemptID, kind string) (string, error) {
	if s.practice == nil {
		return "", ErrSpeechUnavailable
	}
	text, err := s.practice.SpeechText(ctx, attemptID, kind)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" || len(text) > tts.MaxTextBytes {
		return "", ErrInvalidSpeechContent
	}
	return text, nil
}

// Synthesize requests audio generation from the TTS client.
func (s *SpeechService) Synthesize(ctx context.Context, userID, text, voice string) (*http.Response, error) {
	if s.client == nil {
		return nil, ErrSpeechNotConfigured
	}
	return s.client.Synthesize(ctx, userID, text, voice)
}

// StreamAudio writes an NDJSON stream of audio chunks to the HTTP response.
func (s *SpeechService) StreamAudio(w http.ResponseWriter, revision string, body io.Reader) error {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no")
	encoder := json.NewEncoder(w)
	flush := http.NewResponseController(w).Flush
	if err := encoder.Encode(map[string]string{"revision": revision}); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	buf := make([]byte, 16384)
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			if err := encoder.Encode(struct {
				Audio []byte `json:"audio"`
			}{buf[:n]}); err != nil {
				return err
			}
			if err := flush(); err != nil {
				return err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				_ = encoder.Encode(map[string]bool{"done": true})
				return nil
			}
			return readErr
		}
	}
}
