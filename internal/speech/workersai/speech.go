// Package workersai provides client bindings to transcribe audio via Cloudflare Workers AI.
package workersai

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/aleemkin/reka/internal/speech"
	recording "github.com/aleemkin/reka/internal/speech/audio"
)

// SpeechTask identifies the task type for Workers AI rate limiting.
const SpeechTask = "speech"

// Transcriber delegates transcription tasks to Cloudflare Workers AI account pools.
type Transcriber struct {
	client   *Client
	accounts []string
	model    string
}

// NewTranscriber creates a Transcriber using the provided Workers AI client and model.
func NewTranscriber(client *Client, model string) (*Transcriber, error) {
	if client == nil || model == "" {
		return nil, errors.New("a Workers AI client and speech model are required")
	}
	names := make([]string, 0, len(client.accounts))
	for name := range client.accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	return &Transcriber{client: client, accounts: names, model: model}, nil
}

// Transcribe sends a recording to Workers AI and returns the parsed transcript.
func (t *Transcriber) Transcribe(ctx context.Context, data []byte, opts speech.TranscribeOpts) (*speech.Transcript, error) {
	if _, _, err := recording.Format(data); err != nil {
		return nil, err
	}
	if len(opts.InitialPrompt) > 600 || len(opts.Language) > 16 || opts.Beam < 0 || opts.Beam > 10 {
		return nil, errors.New("invalid speech options")
	}
	payload := map[string]any{"audio": base64.StdEncoding.EncodeToString(data), "task": "transcribe", "vad_filter": opts.VAD, "condition_on_previous_text": false}
	if opts.Language != "" && opts.Language != "auto" {
		payload["language"] = opts.Language
	}
	if opts.InitialPrompt != "" {
		payload["initial_prompt"] = opts.InitialPrompt
	}
	if opts.Beam > 0 {
		payload["beam_size"] = opts.Beam
	}
	var result whisperResult
	err := dispatch(ctx, t.accounts, SpeechTask, func(ctx context.Context, account string) error {
		return t.client.runModel(ctx, account, t.model, payload, &result)
	})
	if err != nil {
		return nil, err
	}
	duration := recording.DefaultMaxDurationMS
	if result.Info.Duration > 0 && !math.IsNaN(result.Info.Duration) && !math.IsInf(result.Info.Duration, 0) {
		duration = int(result.Info.Duration * 1000)
	}
	return result.transcript(opts.Language, duration)
}

type whisperResult struct {
	Text string `json:"text"`
	Info struct {
		Language string  `json:"language"`
		Duration float64 `json:"duration"`
	} `json:"transcription_info"`
	Segments []struct {
		Start, End       float64
		Text             string
		AvgLogprob       float64 `json:"avg_logprob"`
		NoSpeechProb     float64 `json:"no_speech_prob"`
		CompressionRatio float64 `json:"compression_ratio"`
		Words            []struct {
			Word                    string
			Start, End, Probability *float64
		}
	} `json:"segments"`
}

func (w whisperResult) transcript(language string, durationMS int) (*speech.Transcript, error) {
	if math.IsNaN(w.Info.Duration) || math.IsInf(w.Info.Duration, 0) || w.Info.Duration < 0 || w.Info.Duration*1000 > recording.DefaultMaxDurationMS {
		return nil, errors.New("invalid audio duration")
	}
	out := &speech.Transcript{DurationMS: int(w.Info.Duration * 1000), Text: strings.TrimSpace(w.Text), Language: w.Info.Language}
	if out.Language == "" && language != "auto" {
		out.Language = language
	}
	validTime := func(start, end float64) bool {
		return !math.IsNaN(start) && !math.IsNaN(end) && !math.IsInf(start, 0) && !math.IsInf(end, 0) && start >= 0 && end >= start && end*1000 <= float64(durationMS+1000)
	}
	if len(w.Segments) > 10000 {
		return nil, errors.New("too many speech segments")
	}
	complete := true
	for _, s := range w.Segments {
		if !validTime(s.Start, s.End) {
			return nil, errors.New("invalid speech timestamps")
		}
		out.Segments = append(out.Segments, speech.Segment{StartMS: int(s.Start * 1000), EndMS: int(s.End * 1000), Text: strings.TrimSpace(s.Text), AvgLogprob: s.AvgLogprob, NoSpeechProb: s.NoSpeechProb, CompressionRatio: s.CompressionRatio})
		for _, word := range s.Words {
			if word.Start == nil || word.End == nil || word.Probability == nil {
				complete = false
				continue
			}
			if len(out.Words) >= 20000 || !validTime(*word.Start, *word.End) || *word.Probability < 0 || *word.Probability > 1 {
				return nil, errors.New("invalid speech word alignment")
			}
			out.Words = append(out.Words, speech.Word{Word: strings.TrimSpace(word.Word), StartMS: int(*word.Start * 1000), EndMS: int(*word.End * 1000), Probability: *word.Probability})
		}
	}
	if !complete {
		out.Words = nil
	}
	out.WordTimingAvailable = len(out.Words) > 0
	for _, segment := range out.Segments {
		out.DurationMS = max(out.DurationMS, segment.EndMS)
	}
	return out, nil
}
