// Package speech adapts the hosted Workers AI Whisper model. No local model or
// inference runtime is loaded. Audio and provider responses are never logged.
package speech

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/transport"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const Model = "@cf/openai/whisper-large-v3-turbo"
const MaxAudioBytes = 16000*2*300 + 44

type Client struct {
	account, token string
	http           *http.Client
	endpoint       string
}

func New(account, token string) (*Client, error) {
	account = strings.ToLower(account)
	if !regexp.MustCompile(`^[a-fA-F0-9]{32}$`).MatchString(account) || strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("valid Cloudflare account and Workers AI token required")
	}
	return &Client{account: account, token: token, endpoint: "https://api.cloudflare.com/client/v4/accounts/" + account + "/ai/run/" + Model, http: &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// ValidateWAV checks the canonical Core wire encoding before base64 allocation.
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

type ProviderError struct{ Status int }

func (e *ProviderError) Error() string {
	return fmt.Sprintf("speech provider returned status %d", e.Status)
}
func (c *Client) Transcribe(ctx context.Context, r *v1.TranscriptionRequest) (out *v1.Transcript, err error) {
	ctx, done := transport.Start(ctx, "asr.cloudflare")
	defer func() { done(err) }()
	duration, err := ValidateWAV(r.Wav)
	if err != nil {
		return nil, err
	}
	if err := ValidateOptions(r); err != nil {
		return nil, err
	}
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
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("speech provider request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &ProviderError{Status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return nil, errors.New("reading speech provider failed")
	}
	if len(body) > 1<<20 {
		return nil, errors.New("speech response exceeds limit")
	}
	var envelope struct {
		Success bool `json:"success"`
		Result  struct {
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
		} `json:"result"`
	}
	if json.Unmarshal(body, &envelope) != nil || !envelope.Success {
		return nil, errors.New("invalid speech provider response")
	}
	out = &v1.Transcript{Text: strings.TrimSpace(envelope.Result.Text), Language: envelope.Result.Info.Language}
	if out.Language == "" && r.Language != "auto" {
		out.Language = r.Language
	}
	validTime := func(start, end float64) bool {
		return !math.IsNaN(start) && !math.IsNaN(end) && !math.IsInf(start, 0) && !math.IsInf(end, 0) && start >= 0 && end >= start && end*1000 <= float64(duration+1000)
	}
	if len(envelope.Result.Segments) > 10000 {
		return nil, errors.New("too many speech segments")
	}
	completeAlignment := true
	for _, s := range envelope.Result.Segments {
		if !validTime(s.Start, s.End) {
			return nil, errors.New("invalid speech timestamps")
		}
		out.Segments = append(out.Segments, &v1.Segment{StartMs: int32(s.Start * 1000), EndMs: int32(s.End * 1000), Text: strings.TrimSpace(s.Text), AvgLogprob: s.AvgLogprob, NoSpeechProb: s.NoSpeechProb, CompressionRatio: s.CompressionRatio})
		for _, w := range s.Words {
			if w.Start == nil || w.End == nil || w.Probability == nil {
				completeAlignment = false
				continue
			}
			if len(out.Words) >= 20000 || !validTime(*w.Start, *w.End) || *w.Probability < 0 || *w.Probability > 1 {
				return nil, errors.New("invalid speech word alignment")
			}
			out.Words = append(out.Words, &v1.Word{Word: strings.TrimSpace(w.Word), StartMs: int32(*w.Start * 1000), EndMs: int32(*w.End * 1000), Probability: *w.Probability})
		}
	}
	if !completeAlignment {
		out.Words = nil
	}
	// Missing word alignments remain unavailable; never synthesize confidence or timing.
	out.WordTimingAvailable = len(out.Words) > 0
	return out, nil
}

func ValidateOptions(r *v1.TranscriptionRequest) error {
	if len(r.InitialPrompt) > 600 || len(r.Language) > 16 || r.BeamSize < 0 || r.BeamSize > 10 {
		return errors.New("invalid speech options")
	}
	return nil
}
