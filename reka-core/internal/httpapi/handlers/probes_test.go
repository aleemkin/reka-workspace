package handlers

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProbeSanitizesAndBounds(t *testing.T) {
	w := httptest.NewRecorder()
	Probe(func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > time.Second {
			t.Fatal("probe not bounded")
		}
		return errors.New("secret database diagnostics")
	})(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
func TestHostedHealthDoesNotAdvertiseInternalPin(t *testing.T) {
	w := httptest.NewRecorder()
	HealthHandler("id", "version", "", "host", time.Now())(w, httptest.NewRequest("GET", "/healthz", nil))
	if strings.Contains(w.Body.String(), "spki_pin") || !strings.Contains(w.Body.String(), `"tls_mode":"webpki"`) {
		t.Fatal(w.Body.String())
	}
}
