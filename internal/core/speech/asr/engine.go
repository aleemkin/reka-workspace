package asr

import (
	"context"
)

// TranscribeOpts specifies runtime tuning options for an automated speech recognition request.
type TranscribeOpts struct {
	Language       string // Target ISO 639-1 code or "auto"
	InitialPrompt  string // Acoustic biasing prompt containing expected vocabulary/key terms
	WordTimestamps bool   // Whether to request millisecond-level word alignment tokens
	VAD            bool   // Whether to apply VAD within the engine
	Beam           int    // Beam search width (e.g. 5) or 1 for greedy decoding
}

// Word contains word-level acoustic alignment and decoder confidence probability.
type Word struct {
	Word        string  `json:"word"`
	StartMS     int     `json:"start_ms"`
	EndMS       int     `json:"end_ms"`
	Probability float64 `json:"probability"`
}

// Segment represents a continuous transcribed speech utterance segment.
type Segment struct {
	StartMS          int     `json:"start_ms"`
	EndMS            int     `json:"end_ms"`
	Text             string  `json:"text"`
	AvgLogprob       float64 `json:"avg_logprob"`
	NoSpeechProb     float64 `json:"no_speech_prob"`
	CompressionRatio float64 `json:"compression_ratio"`
}

// Transcript contains the full recognition output from an ASR engine execution.
type Transcript struct {
	WordTimingAvailable bool      `json:"word_timing_available"`
	Text                string    `json:"text"`
	Language            string    `json:"language"`
	Segments            []Segment `json:"segments"`
	Words               []Word    `json:"words"`
}

// ASREngine defines the standardized contract for speech-to-text engines.
// Implementations accept 16 kHz mono float32 PCM samples.
type ASREngine interface {
	// Transcribe processes 16kHz mono float32 PCM samples and returns a structured Transcript.
	Transcribe(ctx context.Context, pcm []float32, opts TranscribeOpts) (*Transcript, error)

	// Ping checks connectivity and model health of the underlying speech recognition service.
	Ping(ctx context.Context) error
}
