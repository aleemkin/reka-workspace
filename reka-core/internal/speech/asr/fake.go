package asr

import (
	"context"
	"strings"
)

// FakeASREngine is a test fixture implementing ASREngine without external network dependencies.
type FakeASREngine struct {
	FixedTranscript *Transcript
	FixedError      error
	PingError       error
	LastOpts        TranscribeOpts
	LastPCMLen      int
}

// Transcribe records invocation parameters and returns the configured mock transcript.
func (f *FakeASREngine) Transcribe(ctx context.Context, pcm []float32, opts TranscribeOpts) (*Transcript, error) {
	f.LastPCMLen = len(pcm)
	f.LastOpts = opts

	if f.FixedError != nil {
		return nil, f.FixedError
	}
	if f.FixedTranscript != nil {
		return f.FixedTranscript, nil
	}

	// Default fallback response
	return &Transcript{
		Text:     "test transcript",
		Language: "en",
		Segments: []Segment{
			{StartMS: 0, EndMS: 1000, Text: "test transcript", AvgLogprob: -0.2, NoSpeechProb: 0.01},
		},
		Words: []Word{
			{Word: "test", StartMS: 0, EndMS: 400, Probability: 0.95},
			{Word: "transcript", StartMS: 420, EndMS: 1000, Probability: 0.98},
		},
	}, nil
}

// Ping returns the configured PingError.
func (f *FakeASREngine) Ping(ctx context.Context) error {
	return f.PingError
}

// Ensure FakeASREngine implements ASREngine.
var _ ASREngine = (*FakeASREngine)(nil)

// MockTranscript helper to construct a Transcript from plain text.
func MockTranscript(text string) *Transcript {
	words := strings.Fields(text)
	wordList := make([]Word, len(words))
	for i, w := range words {
		wordList[i] = Word{
			Word:        w,
			StartMS:     i * 300,
			EndMS:       (i + 1) * 300,
			Probability: 0.95,
		}
	}
	return &Transcript{
		Text:     text,
		Language: "en",
		Segments: []Segment{
			{StartMS: 0, EndMS: len(words) * 300, Text: text, AvgLogprob: -0.15, NoSpeechProb: 0.02},
		},
		Words: wordList,
	}
}
