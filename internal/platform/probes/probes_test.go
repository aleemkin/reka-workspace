package probes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbes(t *testing.T) {
	ready := true
	handler := Handler(func(context.Context) error {
		if !ready {
			return errors.New("database unavailable")
		}
		return nil
	})
	status := func(path string) int {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder.Code
	}
	if status("/livez") != http.StatusOK || status("/readyz") != http.StatusOK {
		t.Fatal("healthy probes failed")
	}
	ready = false
	if status("/livez") != http.StatusOK {
		t.Fatal("liveness must not depend on dependencies")
	}
	if status("/readyz") != http.StatusServiceUnavailable {
		t.Fatal("readiness ignored a failed check")
	}
}
