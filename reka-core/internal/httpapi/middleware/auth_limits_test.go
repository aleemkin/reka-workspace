package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/httpapi/middleware"
)

func TestAuthAdmissionBoundsConcurrencyAndTrackedPeers(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	limited := middleware.AuthLimits(middleware.AuthLimitsConfig{Concurrent: 1})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		limited.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/v1/auth/exchange", nil))
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("auth operation not admitted")
	}
	rejected := httptest.NewRecorder()
	limited.ServeHTTP(rejected, httptest.NewRequest("POST", "/api/v1/auth/exchange", nil))
	close(release)
	<-done
	if rejected.Code != http.StatusTooManyRequests || rejected.Header().Get("Retry-After") == "" || rejected.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("auth overload response: %d %+v", rejected.Code, rejected.Header())
	}

	peers := middleware.AuthLimits(middleware.AuthLimitsConfig{MaxIPs: 1})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, item := range []struct {
		peer string
		want int
	}{{"192.0.2.1:1", 204}, {"192.0.2.2:2", 429}, {"192.0.2.1:3", 204}} {
		req := httptest.NewRequest("GET", "/api/v1/auth/google/login", nil)
		req.RemoteAddr = item.peer
		rec := httptest.NewRecorder()
		peers.ServeHTTP(rec, req)
		if rec.Code != item.want {
			t.Fatalf("peer %s status %d, want %d", item.peer, rec.Code, item.want)
		}
	}
}
