// Package httpapi defines HTTP routing, middleware, and request dispatching for reka-server.
//
// File audio_test.go tests binary audio upload handling, format decoding, and VAD evaluation.
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/service/auth"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/httpapi/handlers"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/speech/audio"
)

func TestAudioHealthFailureSanitizesProviderDiagnostics(t *testing.T) {
	svc := speech.NewService(&asr.FakeASREngine{PingError: errors.New("private transport diagnostic")})
	rec := httptest.NewRecorder()
	handlers.AudioHealthHandler(svc, "/run/reka/whisper.sock").ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/audio/health", nil))
	var response handlers.AudioHealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusServiceUnavailable || response.Error != "ASR unavailable" || bytes.Contains(rec.Body.Bytes(), []byte("private transport diagnostic")) {
		t.Fatalf("unsafe audio health response: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAudioHealthEndpoint(t *testing.T) {
	fakeEngine := &asr.FakeASREngine{}
	svc := speech.NewService(fakeEngine)

	router := httpapi.NewRouter(httpapi.RouterConfig{
		ServerID:      "test-server-id",
		Version:       "1.0.0",
		SpeechService: svc,
		ASRURL:        "http://localhost:8178",
		StartTime:     time.Now(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audio/health", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var resp struct {
		Status string `json:"status"`
		ASRURL string `json:"asr_url"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal health response: %v", err)
	}

	if resp.Status != "ok" {
		t.Errorf("status = %q, want 'ok'", resp.Status)
	}
	if resp.ASRURL != "http://localhost:8178" {
		t.Errorf("asr_url = %q, want 'http://localhost:8178'", resp.ASRURL)
	}
}

func TestAudioTranscribeEndpoint(t *testing.T) {
	db := testdb.Open(t)
	authSvc := auth.NewService(storeAuth.NewAuthRepo(db), knowledge.NewVaultRepo(db), nil, model.NewULIDGen(), model.RealClock{})
	_, token, err := authSvc.CreateUserWithToken(context.Background(), "audio@local", "Audio", "test")
	if err != nil {
		t.Fatal(err)
	}
	fakeEngine := &asr.FakeASREngine{
		FixedTranscript: asr.MockTranscript("hello from audio endpoint"),
	}
	svc := speech.NewService(fakeEngine)

	router := httpapi.NewRouter(httpapi.RouterConfig{
		ServerID:      "test-server-id",
		AuthService:   authSvc,
		Version:       "1.0.0",
		SpeechService: svc,
		ASRURL:        "http://localhost:8178",
		StartTime:     time.Now(),
	})

	// Generate 1s tone audio
	samples := make([]float32, 16000)
	for i := 2000; i < 14000; i++ {
		tSec := float64(i) / 16000.0
		samples[i] = float32(0.5 * math.Sin(2.0*math.Pi*440.0*tSec))
	}
	wavBytes, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatalf("EncodeWAV: %v", err)
	}

	// Multipart upload
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("file", "test.wav")
	_, _ = part.Write(wavBytes)
	_ = writer.WriteField("language", "en")
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/audio/transcribe", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var res speech.TranscribeResult
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal transcribe response: %v", err)
	}

	if res.Text != "hello from audio endpoint" {
		t.Errorf("Text = %q, want 'hello from audio endpoint'", res.Text)
	}
	if res.DurationMS != 1000 {
		t.Errorf("DurationMS = %d, want 1000", res.DurationMS)
	}
}
