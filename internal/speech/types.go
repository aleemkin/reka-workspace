package speech

import (
	"context"

	"github.com/aleemkin/reka/internal/speech/audio"
)

var (
	ErrEmptyAudio             = audio.ErrEmptyAudio
	ErrUnsupportedAudioFormat = audio.ErrUnsupportedAudioFormat
)

type TranscribeRequest struct {
	AudioData     []byte
	Language      string
	InitialPrompt string
}

type TranscribeResult struct {
	WordTimingAvailable bool      `json:"word_timing_available"`
	Text                string    `json:"text"`
	Language            string    `json:"language"`
	DurationMS          int       `json:"duration_ms"`
	SpeechMS            int       `json:"speech_ms"`
	LeadingSilenceMS    int       `json:"leading_silence_ms"`
	Segments            []Segment `json:"segments"`
	Words               []Word    `json:"words"`
}

type TranscribeOpts struct {
	Language      string
	InitialPrompt string
	VAD           bool
	Beam          int
}

type Word struct {
	Word        string  `json:"word"`
	StartMS     int     `json:"start_ms"`
	EndMS       int     `json:"end_ms"`
	Probability float64 `json:"probability"`
}

type Segment struct {
	StartMS          int     `json:"start_ms"`
	EndMS            int     `json:"end_ms"`
	Text             string  `json:"text"`
	AvgLogprob       float64 `json:"avg_logprob"`
	NoSpeechProb     float64 `json:"no_speech_prob"`
	CompressionRatio float64 `json:"compression_ratio"`
}

type Transcript struct {
	DurationMS          int       `json:"duration_ms"`
	WordTimingAvailable bool      `json:"word_timing_available"`
	Text                string    `json:"text"`
	Language            string    `json:"language"`
	Segments            []Segment `json:"segments"`
	Words               []Word    `json:"words"`
}

type ASREngine interface {
	Transcribe(ctx context.Context, data []byte, opts TranscribeOpts) (*Transcript, error)
}
