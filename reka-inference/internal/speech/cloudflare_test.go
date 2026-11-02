package speech

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func wav(seconds int) []byte {
	w := make([]byte, 44+32000*seconds)
	copy(w, "RIFF")
	binary.LittleEndian.PutUint32(w[4:8], uint32(len(w)-8))
	copy(w[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(w[16:20], 16)
	binary.LittleEndian.PutUint16(w[20:22], 1)
	binary.LittleEndian.PutUint16(w[22:24], 1)
	binary.LittleEndian.PutUint32(w[24:28], 16000)
	binary.LittleEndian.PutUint32(w[28:32], 32000)
	binary.LittleEndian.PutUint16(w[32:34], 2)
	binary.LittleEndian.PutUint16(w[34:36], 16)
	copy(w[36:], "data")
	binary.LittleEndian.PutUint32(w[40:44], uint32(len(w)-44))
	return w
}
func TestWorkersAIRequestAndHonestAlignment(t *testing.T) {
	audio := wav(2)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing authentication")
		}
		var payload map[string]any
		if json.NewDecoder(r.Body).Decode(&payload) != nil {
			t.Error("invalid payload")
		}
		decoded, err := base64.StdEncoding.DecodeString(payload["audio"].(string))
		if err != nil || !bytes.Equal(decoded, audio) {
			t.Error("audio changed")
		}
		if payload["task"] != "transcribe" || payload["initial_prompt"] != "vocabulary" {
			t.Error("options lost")
		}
		w.Write([]byte(`{"success":true,"result":{"text":" Hello world ","transcription_info":{"language":"en"},"segments":[{"start":0,"end":1.5,"text":"Hello world","avg_logprob":-0.2}]}}`))
	}))
	defer server.Close()
	c, _ := New(strings.Repeat("a", 32), "secret")
	c.endpoint = server.URL
	c.http = server.Client()
	out, err := c.Transcribe(context.Background(), &v1.TranscriptionRequest{Wav: audio, Language: "en", InitialPrompt: "vocabulary", BeamSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "Hello world" || len(out.Segments) != 1 || len(out.Words) != 0 || out.WordTimingAvailable || calls != 1 {
		t.Fatalf("unexpected transcription: %+v", out)
	}
}
func TestInvalidAndExpandingAudioRejectedBeforeDispatch(t *testing.T) {
	for _, mutate := range []func([]byte) []byte{func(w []byte) []byte { return w[:20] }, func(w []byte) []byte { binary.LittleEndian.PutUint32(w[40:44], ^uint32(0)); return w }, func(w []byte) []byte { binary.LittleEndian.PutUint32(w[24:28], 1); return w }, func(w []byte) []byte { return wav(301) }} {
		if _, err := ValidateWAV(mutate(wav(1))); err == nil {
			t.Fatal("malformed WAV accepted")
		}
	}
	if duration, err := ValidateWAV(wav(300)); err != nil || duration != 300000 {
		t.Fatalf("boundary rejected: %d %v", duration, err)
	}
}

func TestMissingWordConfidenceDoesNotBecomeZeroConfidence(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"result":{"text":"hello","segments":[{"start":0,"end":1,"text":"hello","words":[{"word":"hello","start":0,"end":1}]}]}}`))
	}))
	defer s.Close()
	c, _ := New(strings.Repeat("a", 32), "secret")
	c.endpoint, c.http = s.URL, s.Client()
	out, err := c.Transcribe(context.Background(), &v1.TranscriptionRequest{Wav: wav(1)})
	if err != nil || out.Text != "hello" || out.WordTimingAvailable || len(out.Words) != 0 {
		t.Fatalf("missing acoustic evidence was fabricated: %+v %v", out, err)
	}
}
func TestProviderLimitsErrorsAndCancellation(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"overflow", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(strings.Repeat("x", (1<<20)+1))) }},
		{"malformed", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"success":false,"errors":[{"message":"secret diagnostic"}]}`))
		}},
		{"rate_limited", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429); w.Write([]byte("secret diagnostic")) }},
		{"invalid_timing", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"success":true,"result":{"text":"x","segments":[{"start":0,"end":900}]}}`))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(tc.handler)
			defer s.Close()
			c, _ := New(strings.Repeat("a", 32), "secret")
			c.endpoint = s.URL
			c.http = s.Client()
			_, err := c.Transcribe(context.Background(), &v1.TranscriptionRequest{Wav: wav(1)})
			if err == nil || strings.Contains(err.Error(), "secret diagnostic") {
				t.Fatalf("unsanitized/missing error: %v", err)
			}
		})
	}
	started := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
	}))
	defer s.Close()
	c, _ := New(strings.Repeat("a", 32), "secret")
	c.endpoint = s.URL
	c.http = s.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := c.Transcribe(ctx, &v1.TranscriptionRequest{Wav: wav(1)})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation lost: %v", err)
	}
	<-started
}
