package speech

import (
	"io"

	"github.com/aleemkin/reka/internal/core/speech/analysis/hallucination"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio"
)

// Common error definitions exported for speech callers.
var (
	// ErrEmptyAudio indicates submitted audio data was 0 bytes.
	ErrEmptyAudio = audio.ErrEmptyAudio

	// ErrAudioTooLong indicates submitted audio exceeded the maximum allowed duration.
	ErrAudioTooLong = audio.ErrAudioTooLong

	// ErrUnsupportedAudioFormat indicates the audio format could not be decoded or transcoded.
	ErrUnsupportedAudioFormat = audio.ErrUnsupportedAudioFormat
)

// Result types shared by the speech pipeline and its callers.
type (
	HallucinationResult = hallucination.Result
)

// TranscribeRequest encapsulates input parameters for transcribing an audio recording.
type TranscribeRequest struct {
	AudioData     []byte
	AudioReader   io.Reader
	Language      string
	InitialPrompt string
	FFmpegPath    string
}

// TranscribeResult packages the complete output of the speech recognition pipeline.
type TranscribeResult struct {
	WordTimingAvailable bool                `json:"word_timing_available"`
	Text                string              `json:"text"`
	Language            string              `json:"language"`
	DurationMS          int                 `json:"duration_ms"`
	SpeechMS            int                 `json:"speech_ms"`
	LeadingSilenceMS    int                 `json:"leading_silence_ms"`
	Segments            []asr.Segment       `json:"segments"`
	Words               []asr.Word          `json:"words"`
	Hallucination       HallucinationResult `json:"hallucination"`
}
