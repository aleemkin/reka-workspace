package workersai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
)

const invocationID = "0123456789abcdef0123456789abcdef"

func speechRequest(seconds int) *v1.TranscriptionRequest {
	return &v1.TranscriptionRequest{Wav: wav(seconds), TenantId: "owner", InvocationId: invocationID, Language: "en", InitialPrompt: "vocabulary", BeamSize: 5}
}

func TestTranscribeSendsAudioAndKeepsHonestAlignment(t *testing.T) {
	audio := wav(2)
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
	admission := newAdmission("a")
	tr, _ := NewTranscriber(mustClient(t, server.URL, "a"), admission, "@cf/openai/whisper-large-v3-turbo", 47)
	request := speechRequest(2)
	request.Wav = audio
	out, err := tr.Transcribe(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "Hello world" || len(out.Segments) != 1 || len(out.Words) != 0 || out.WordTimingAvailable {
		t.Fatalf("unexpected transcription: %+v", out)
	}
	r := admission.reserved[0]
	if r.ID != invocationID || r.Task != SpeechTask || r.EstimatedNeurons != 2 || admission.settled[invocationID] != "success" {
		t.Fatalf("speech admission: %+v %v", r, admission.settled)
	}
}

func TestTranscribeFailsOverWithDistinctAttemptIDs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer token-a" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"success":true,"result":{"text":"ok"}}`))
	}))
	defer server.Close()
	admission := newAdmission("a", "b")
	tr, _ := NewTranscriber(mustClient(t, server.URL, "a", "b"), admission, "whisper", 47)
	if _, err := tr.Transcribe(context.Background(), speechRequest(1)); err != nil {
		t.Fatal(err)
	}
	if len(admission.reserved) != 2 || admission.reserved[1].ID == invocationID || len(admission.reserved[1].ID) != 32 || admission.failures["a"] != "authentication" {
		t.Fatalf("failover attempts: %+v %v", admission.reserved, admission.failures)
	}
}

func TestInvalidAudioIsRejectedBeforeAdmission(t *testing.T) {
	admission := newAdmission("a")
	tr, _ := NewTranscriber(mustClient(t, "http://127.0.0.1:1", "a"), admission, "whisper", 47)
	for _, mutate := range []func([]byte) []byte{
		func(w []byte) []byte { return w[:20] },
		func(w []byte) []byte { binary.LittleEndian.PutUint32(w[40:44], ^uint32(0)); return w },
		func(w []byte) []byte { binary.LittleEndian.PutUint32(w[24:28], 1); return w },
		func([]byte) []byte { return wav(301) },
	} {
		request := speechRequest(1)
		request.Wav = mutate(wav(1))
		if _, err := tr.Transcribe(context.Background(), request); err == nil {
			t.Fatal("malformed WAV accepted")
		}
	}
	if duration, err := ValidateWAV(wav(300)); err != nil || duration != 300000 {
		t.Fatalf("boundary rejected: %d %v", duration, err)
	}
	if len(admission.reserved) != 0 {
		t.Fatal("invalid audio reached admission")
	}
}

func TestSpeechErrorsAreSanitizedAndCancellationKept(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"malformed": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"success":false,"errors":[{"message":"secret diagnostic"}]}`))
		},
		"invalid timing": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"success":true,"result":{"text":"x","segments":[{"start":0,"end":900}]}}`))
		},
		"bad request": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400); w.Write([]byte("secret diagnostic")) },
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			defer server.Close()
			tr, _ := NewTranscriber(mustClient(t, server.URL, "a"), newAdmission("a"), "whisper", 47)
			if _, err := tr.Transcribe(context.Background(), speechRequest(1)); err == nil || strings.Contains(err.Error(), "secret diagnostic") {
				t.Fatalf("unsanitized or missing error: %v", err)
			}
		})
	}
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	admission := newAdmission("a")
	tr, _ := NewTranscriber(mustClient(t, server.URL, "a"), admission, "whisper", 47)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := tr.Transcribe(ctx, speechRequest(1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation lost: %v", err)
	}
	<-started
	if len(admission.settled) != 0 {
		t.Fatal("interrupted speech settled as a definite outcome")
	}
}
