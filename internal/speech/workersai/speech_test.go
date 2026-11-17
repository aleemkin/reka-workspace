package workersai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/speech"
	speechcontract "github.com/aleemkin/reka/internal/speech/quota"
	"github.com/aleemkin/reka/internal/testkit/fakes"
)

func transcribe(tr *Transcriber, ctx context.Context) (*speech.Transcript, error) {
	return tr.Transcribe(ctx, fakes.ToneWAV(), speech.TranscribeOpts{})
}

func TestTranscribeSendsAudioAndKeepsHonestAlignment(t *testing.T) {
	audio := append([]byte{0x1a, 0x45, 0xdf, 0xa3}, make([]byte, 24)...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token-a" || !strings.HasSuffix(r.URL.Path, "/ai/run/@cf/openai/whisper-large-v3-turbo") {
			t.Error("wrong account or model")
		}
		var payload map[string]any
		if json.NewDecoder(r.Body).Decode(&payload) != nil {
			t.Error("invalid payload")
		}
		if decoded, err := base64.StdEncoding.DecodeString(payload["audio"].(string)); err != nil || !bytes.Equal(decoded, audio) {
			t.Error("audio changed")
		}
		if payload["task"] != "transcribe" || payload["initial_prompt"] != "vocabulary" || payload["language"] != "en" {
			t.Error("options lost")
		}
		w.Write([]byte(`{"success":true,"result":{"text":" Hello world ","transcription_info":{"language":"en"},"segments":[{"start":0,"end":1.5,"text":"Hello world","avg_logprob":-0.2,"words":[{"word":"Hello","start":0,"end":0.5}]}]}}`))
	}))
	defer server.Close()
	tr, err := NewTranscriber(mustClient(t, server.URL, "a"), "@cf/openai/whisper-large-v3-turbo")
	if err != nil {
		t.Fatal(err)
	}
	out, err := tr.Transcribe(context.Background(), audio, speech.TranscribeOpts{Language: "en", InitialPrompt: "vocabulary", Beam: 5})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "Hello world" || len(out.Segments) != 1 || len(out.Words) != 0 || out.WordTimingAvailable {
		t.Fatalf("unexpected transcription: %+v", out)
	}
}

func TestTranscribeFailsOver(t *testing.T) {
	for _, failure := range []struct {
		name, body string
		status     int
	}{
		{"unauthorized", "", 401},
		{"rate limit", "", 429},
		{"capacity", `{"errors":[{"code":3040}]}`, 400},
		{"daily quota", `{"errors":[{"code":3036}]}`, 429},
		{"server error", "", 503},
	} {
		t.Run(failure.name, func(t *testing.T) {
			triedA := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == "Bearer token-a" {
					triedA = true
					w.WriteHeader(failure.status)
					w.Write([]byte(failure.body))
					return
				}
				w.Write([]byte(`{"success":true,"result":{"text":"ok"}}`))
			}))
			defer server.Close()
			tr, err := NewTranscriber(mustClient(t, server.URL, "a", "b"), "whisper")
			if err != nil {
				t.Fatal(err)
			}
			out, err := transcribe(tr, t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !triedA || out.Text != "ok" {
				t.Fatalf("expected failover from a to b, got text=%s, triedA=%v", out.Text, triedA)
			}
		})
	}
}

func TestTranscribeDefersWhenAccountsAreExhausted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer token-a" {
			w.Header().Set("Retry-After", "600")
		} else {
			w.Header().Set("Retry-After", "300")
		}
		w.WriteHeader(503)
	}))
	defer server.Close()
	tr, _ := NewTranscriber(mustClient(t, server.URL, "a", "b"), "whisper")
	started := time.Now()
	var retry *speechcontract.RetryError
	if _, err := transcribe(tr, t.Context()); !errors.As(err, &retry) {
		t.Fatalf("expected capacity deferral, got %v", err)
	}
	if retry.At.Before(started.Add(5*time.Minute)) || retry.At.After(time.Now().Add(11*time.Minute)) {
		t.Fatalf("retry should match the earliest account cooldown, got %s", retry.At)
	}
}

func TestInterruptedSpeechIsNotSettledOrRepeated(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()
	tr, _ := NewTranscriber(mustClient(t, server.URL, "a", "b"), "whisper")
	if _, err := transcribe(tr, t.Context()); !errors.Is(err, errNotSettled) {
		t.Fatalf("expected unknown outcome, got %v", err)
	}
}
