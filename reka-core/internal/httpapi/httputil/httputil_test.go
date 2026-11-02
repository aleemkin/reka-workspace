// Package httputil provides common HTTP rendering, JSON decoding, and error response utilities.
package httputil_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
)

func TestWriteJSON(t *testing.T) {
	rr := httptest.NewRecorder()
	payload := map[string]string{"message": "success"}

	httputil.WriteJSON(rr, http.StatusOK, payload)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", ct)
	}

	var res map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse json response: %v", err)
	}
	if res["message"] != "success" {
		t.Errorf("expected message success, got %q", res["message"])
	}
}

func TestWriteJSONError(t *testing.T) {
	rr := httptest.NewRecorder()
	httputil.WriteJSONError(rr, http.StatusBadRequest, "invalid param", "field 'name' is required")

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", ct)
	}

	var res httputil.StandardErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse error response: %v", err)
	}
	if res.Error != "invalid param" {
		t.Errorf("expected error 'invalid param', got %q", res.Error)
	}
	if res.Details != "" {
		t.Errorf("internal diagnostic leaked: %q", res.Details)
	}
}

func TestDecodeJSON(t *testing.T) {
	t.Run("valid payload", func(t *testing.T) {
		body := `{"name":"alice","age":30}`
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		rr := httptest.NewRecorder()

		var data struct {
			Name string `json:"name"`
			Age  int    `json:"age"`
		}
		if err := httputil.DecodeJSON(rr, req, &data); err != nil {
			t.Fatalf("unexpected error decoding JSON: %v", err)
		}
		if data.Name != "alice" || data.Age != 30 {
			t.Fatalf("unexpected data: %+v", data)
		}
	})

	t.Run("body exceeds limit", func(t *testing.T) {
		largeData := bytes.Repeat([]byte("a"), 200)
		body := `{"name":"` + string(largeData) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		rr := httptest.NewRecorder()

		var data struct {
			Name string `json:"name"`
		}
		err := httputil.DecodeJSONWithLimit(rr, req, &data, 50)
		if err == nil {
			t.Fatal("expected error for oversized payload, got nil")
		}
	})
}

func TestQueryHelpers(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?limit=25&offset=100&invalid=abc", nil)

	if val := httputil.QueryInt(req, "limit", 10); val != 25 {
		t.Errorf("QueryInt: expected 25, got %d", val)
	}
	if val := httputil.QueryInt(req, "missing", 10); val != 10 {
		t.Errorf("QueryInt default: expected 10, got %d", val)
	}
	if val := httputil.QueryInt(req, "invalid", 10); val != 10 {
		t.Errorf("QueryInt fallback: expected 10, got %d", val)
	}

	if val := httputil.QueryInt64(req, "offset", 0); val != 100 {
		t.Errorf("QueryInt64: expected 100, got %d", val)
	}
	if val := httputil.QueryInt64(req, "missing", 50); val != 50 {
		t.Errorf("QueryInt64 default: expected 50, got %d", val)
	}
	if val := httputil.QueryInt64(req, "invalid", 50); val != 50 {
		t.Errorf("QueryInt64 fallback: expected 50, got %d", val)
	}
}
