package fakes

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/aleemkin/reka/internal/speech"
)

type FakeASREngine struct {
	FixedTranscript *speech.Transcript
	Calls           atomic.Int64
}

func (f *FakeASREngine) Transcribe(_ context.Context, _ []byte, _ speech.TranscribeOpts) (*speech.Transcript, error) {
	f.Calls.Add(1)
	return f.FixedTranscript, nil
}

func MockTranscript(text string) *speech.Transcript {
	words := strings.Fields(text)
	wordList := make([]speech.Word, len(words))
	for i, w := range words {
		wordList[i] = speech.Word{
			Word:        w,
			StartMS:     i * 300,
			EndMS:       (i + 1) * 300,
			Probability: 0.95,
		}
	}
	return &speech.Transcript{
		Text:     text,
		Language: "en",
		Segments: []speech.Segment{
			{StartMS: 0, EndMS: len(words) * 300, Text: text, AvgLogprob: -0.15, NoSpeechProb: 0.02},
		},
		Words: wordList,
	}
}
