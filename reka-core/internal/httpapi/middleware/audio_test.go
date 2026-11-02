package middleware_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
	"github.com/aleemkin/reka-core/internal/httpapi/middleware"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
)

func audioRequest(user string, body []byte) *http.Request {
	r := httptest.NewRequest("POST", "/api/v1/audio/transcribe", bytes.NewReader(body))
	return r.WithContext(middleware.ContextWithUser(context.Background(), &storeAuth.User{ID: user}))
}
func TestAudioWholeBodyCap(t *testing.T) {
	h := middleware.AudioLimitsWithDatabase(100, 2, 1, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := httputil.ReadAudio(w, r); err != nil {
			httputil.AudioReadError(w, err)
			return
		}
		w.WriteHeader(204)
	}))
	for _, test := range []struct{ size, status int }{{100, 204}, {101, 413}} {
		r := audioRequest("user", make([]byte, test.size))
		r.ContentLength = -1
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatalf("size %d status %d", test.size, w.Code)
		}
	}
}
func TestAudioAdmissionReleased(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	h := middleware.AudioLimitsWithDatabase(100, 2, 1, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { entered <- struct{}{}; <-release; w.WriteHeader(204) }))
	done := make(chan struct{})
	go func() { defer close(done); h.ServeHTTP(httptest.NewRecorder(), audioRequest("one", nil)) }()
	<-entered
	w := httptest.NewRecorder()
	h.ServeHTTP(w, audioRequest("one", nil))
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("missing tenant backpressure %d", w.Code)
	}
	close(release)
	<-done
	w = httptest.NewRecorder()
	h.ServeHTTP(w, audioRequest("one", nil))
	if w.Code != 204 {
		t.Fatal("slot leaked")
	}
}
