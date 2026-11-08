// Package httpapi defines HTTP routing, middleware, and request dispatching for the Core API.
//
// File router_test.go tests HTTP router configuration, route matching, and middleware chains.
package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/httpapi/handlers"
)

func TestHealthEndpoint(t *testing.T) {
	router := NewRouter(RouterConfig{
		ServerID:  "01TESTSERVERID000000000000",
		Version:   "v0.0.1",
		SPKIPin:   "sha256/testpin",
		Host:      "192.168.1.50",
		StartTime: time.Now(),
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rr := httptest.NewRecorder()

	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got: %d", rr.Code)
	}

	var resp handlers.HealthResponse
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response failed: %v", err)
	}

	if resp.Status != "ok" {
		t.Errorf("expected status ok, got %q", resp.Status)
	}
	if resp.ServerID != "01TESTSERVERID000000000000" {
		t.Errorf("ServerID mismatch: got %q", resp.ServerID)
	}
	if resp.SPKIPin != "sha256/testpin" {
		t.Errorf("SPKIPin mismatch: got %q", resp.SPKIPin)
	}
}

func TestRouterMiddleware(t *testing.T) {
	router := NewRouter(RouterConfig{
		ServerID:  "01TESTSERVERID000000000000",
		Version:   "v0.0.1",
		StartTime: time.Now(),
	})

	t.Run("CORS preflight OPTIONS request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/healthz", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusNoContent {
			t.Fatalf("expected 204 No Content for OPTIONS, got: %d", rr.Code)
		}
		if rr.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("expected Access-Control-Allow-Origin: *")
		}
		if !strings.Contains(rr.Header().Get("Access-Control-Allow-Methods"), "GET") {
			t.Errorf("expected Access-Control-Allow-Methods to contain GET")
		}
	})

	t.Run("CORS headers present on standard request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got: %d", rr.Code)
		}
		if rr.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("expected Access-Control-Allow-Origin: *")
		}
	})
}
