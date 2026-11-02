package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/httpapi/handlers"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/audio"
	"github.com/aleemkin/reka-core/internal/testkit/fakes"
)

func TestAudioHealthEndpoint(t *testing.T) {
	for _, scenario := range []struct {
		name               string
		failure            error
		status             int
		health, diagnostic string
	}{
		{"available", nil, http.StatusOK, "ok", ""},
		{"provider failure", errors.New("private transport diagnostic"), http.StatusServiceUnavailable, "unhealthy", "ASR unavailable"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			router := httpapi.NewRouter(httpapi.RouterConfig{SpeechService: speech.NewService(&fakes.FakeASREngine{PingError: scenario.failure}), ASRURL: "http://localhost:8178"})
			rec := requestWithToken(router, "GET", "/api/v1/audio/health", nil, "")
			var response handlers.AudioHealthResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if rec.Code != scenario.status || response.Status != scenario.health || response.Error != scenario.diagnostic || response.ASRURL != "http://localhost:8178" || bytes.Contains(rec.Body.Bytes(), []byte("private transport diagnostic")) {
				t.Fatalf("health response: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAudioTranscribeEndpoint(t *testing.T) {
	fixture := newHTTPFixture(t)
	wavBytes := toneWAV(t)

	// Multipart upload
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("file", "test.wav")
	_, _ = part.Write(wavBytes)
	_ = writer.WriteField("language", "en")
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/audio/transcribe", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+fixture.token)
	rr := httptest.NewRecorder()
	fixture.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var res speech.TranscribeResult
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal transcribe response: %v", err)
	}

	if res.Text != "Photosynthesis converts light into chemical energy." {
		t.Errorf("Text = %q, want photosynthesis transcript", res.Text)
	}
	if res.DurationMS != 1000 {
		t.Errorf("DurationMS = %d, want 1000", res.DurationMS)
	}
}

// toneWAV provides one second of voiced audio with quiet edges for VAD.
func toneWAV(t *testing.T) []byte {
	t.Helper()
	samples := make([]float32, 16000)
	for index := 2000; index < 14000; index++ {
		samples[index] = float32(.5 * math.Sin(2*math.Pi*440*float64(index)/16000))
	}
	wav, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatal(err)
	}
	return wav
}
