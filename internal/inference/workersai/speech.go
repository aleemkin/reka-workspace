package workersai

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/contracts/invocation"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

// SpeechTask is the Commerce task name for transcription. Speech counts toward
// account balancing but is not charged to customers.
const SpeechTask = "speech"

// MaxAudioBytes bounds one request to five minutes of 16 kHz mono PCM16.
const MaxAudioBytes = 16000*2*300 + 44

var invocationIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

// Transcriber runs Whisper on Workers AI. Audio and transcripts are never logged.
type Transcriber struct {
	client           *Client
	admission        Admission
	model            string
	neuronsPerMinute float64
}

// NewTranscriber returns a transcriber for the given Whisper model.
func NewTranscriber(client *Client, admission Admission, model string, neuronsPerAudioMinute float64) (*Transcriber, error) {
	if client == nil || admission == nil || model == "" {
		return nil, errors.New("a Workers AI client, admission and speech model are required")
	}
	if neuronsPerAudioMinute <= 0 || math.IsNaN(neuronsPerAudioMinute) {
		return nil, errors.New("speech neurons per audio minute must be positive")
	}
	return &Transcriber{client: client, admission: admission, model: model, neuronsPerMinute: neuronsPerAudioMinute}, nil
}

// ValidateWAV checks the canonical wire encoding before base64 allocation and
// returns the audio duration in milliseconds.
func ValidateWAV(w []byte) (int, error) {
	if len(w) < 46 || len(w) > MaxAudioBytes || string(w[:4]) != "RIFF" || string(w[8:12]) != "WAVE" || int(binary.LittleEndian.Uint32(w[4:8])) != len(w)-8 {
		return 0, errors.New("invalid or oversized WAV")
	}
	if string(w[12:16]) != "fmt " || binary.LittleEndian.Uint32(w[16:20]) != 16 || binary.LittleEndian.Uint16(w[20:22]) != 1 || binary.LittleEndian.Uint16(w[22:24]) != 1 || binary.LittleEndian.Uint32(w[24:28]) != 16000 || binary.LittleEndian.Uint32(w[28:32]) != 32000 || binary.LittleEndian.Uint16(w[32:34]) != 2 || binary.LittleEndian.Uint16(w[34:36]) != 16 || string(w[36:40]) != "data" {
		return 0, errors.New("16kHz mono PCM16 WAV required")
	}
	n := int(binary.LittleEndian.Uint32(w[40:44]))
	if n != len(w)-44 || n%2 != 0 {
		return 0, errors.New("invalid WAV data size")
	}
	return (n*1000 + 31999) / 32000, nil
}

// ValidateOptions bounds caller-supplied decoding options.
func ValidateOptions(r *v1.TranscriptionRequest) error {
	if len(r.InitialPrompt) > 600 || len(r.Language) > 16 || r.BeamSize < 0 || r.BeamSize > 10 {
		return errors.New("invalid speech options")
	}
	return nil
}

// Transcribe admits and runs one transcription. The request's invocation ID
// identifies the first attempt; failover attempts derive their own IDs.
func (t *Transcriber) Transcribe(ctx context.Context, r *v1.TranscriptionRequest) (*v1.Transcript, error) {
	duration, err := ValidateWAV(r.Wav)
	if err != nil {
		return nil, err
	}
	if err := ValidateOptions(r); err != nil {
		return nil, err
	}
	if r.TenantId == "" || !invocationIDPattern.MatchString(r.InvocationId) {
		return nil, errors.New("invalid speech identity")
	}
	neurons := max(int64(math.Ceil(float64(duration)/60000*t.neuronsPerMinute)), 1)
	payload := map[string]any{"audio": base64.StdEncoding.EncodeToString(r.Wav), "task": "transcribe", "vad_filter": r.VadFilter, "condition_on_previous_text": false}
	if r.Language != "" && r.Language != "auto" {
		payload["language"] = r.Language
	}
	if r.InitialPrompt != "" {
		payload["initial_prompt"] = r.InitialPrompt
	}
	if r.BeamSize > 0 {
		payload["beam_size"] = r.BeamSize
	}
	next := func(try int) (commerce.WorkersAIReservation, error) {
		id := r.InvocationId
		if try > 0 {
			digest := sha256.Sum256([]byte(r.InvocationId + ":" + strconv.Itoa(try)))
			id = hex.EncodeToString(digest[:16])
		}
		return commerce.WorkersAIReservation{ID: id, Task: SpeechTask, Model: t.model, EstimatedNeurons: neurons, Identity: invocation.Identity{TenantID: r.TenantId, OperationID: r.OperationId}}, nil
	}
	var out *v1.Transcript
	_, err = run(ctx, t.admission, t.client.Accounts(), next, func(ctx context.Context, a attempt) (commerce.UsageReport, error) {
		var result whisperResult
		if err := t.client.Run(ctx, a.account, t.model, payload, &result); err != nil {
			return commerce.UsageReport{}, err
		}
		transcript, err := result.transcript(r.Language, duration)
		if err != nil {
			// The model ran and consumed neurons even though its output is unusable.
			if settleErr := settle(ctx, t.admission, a.reservation.ID, "success", commerce.UsageReport{Known: true, Neurons: neurons, ActualModel: t.model}); settleErr != nil {
				return commerce.UsageReport{}, settleErr
			}
			return commerce.UsageReport{}, errors.Join(errNotSettled, err)
		}
		out = transcript
		return commerce.UsageReport{Known: true, Neurons: neurons, ActualModel: t.model}, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type whisperResult struct {
	Text string `json:"text"`
	Info struct {
		Language string `json:"language"`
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

// transcript validates timings against the audio duration. Word timings are
// reported only when every word has them; confidence is never synthesized.
func (w whisperResult) transcript(language string, durationMS int) (*v1.Transcript, error) {
	out := &v1.Transcript{Text: strings.TrimSpace(w.Text), Language: w.Info.Language}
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
		out.Segments = append(out.Segments, &v1.Segment{StartMs: int32(s.Start * 1000), EndMs: int32(s.End * 1000), Text: strings.TrimSpace(s.Text), AvgLogprob: s.AvgLogprob, NoSpeechProb: s.NoSpeechProb, CompressionRatio: s.CompressionRatio})
		for _, word := range s.Words {
			if word.Start == nil || word.End == nil || word.Probability == nil {
				complete = false
				continue
			}
			if len(out.Words) >= 20000 || !validTime(*word.Start, *word.End) || *word.Probability < 0 || *word.Probability > 1 {
				return nil, errors.New("invalid speech word alignment")
			}
			out.Words = append(out.Words, &v1.Word{Word: strings.TrimSpace(word.Word), StartMs: int32(*word.Start * 1000), EndMs: int32(*word.End * 1000), Probability: *word.Probability})
		}
	}
	if !complete {
		out.Words = nil
	}
	out.WordTimingAvailable = len(out.Words) > 0
	return out, nil
}
