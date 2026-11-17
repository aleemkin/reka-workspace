package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aleemkin/reka/internal/httpapi/middleware"
)

func TestTokenAuthFailClosed(t *testing.T) {
	handler := middleware.TokenAuth(nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, tc := range []struct {
		path, authorization string
		status              int
	}{
		{"/healthz", "", http.StatusOK},
		{"/api/v1/health", "", http.StatusOK},
		{"/api/v1/vaults", "", http.StatusUnauthorized},
		{"/api/v1/vaults", "invalid", http.StatusUnauthorized},
		{"/api/v1/vaults", "Bearer 01JAYZ9876543210ABCDEFGHJK", http.StatusUnauthorized},
	} {
		request := httptest.NewRequest("GET", tc.path, nil)
		request.Header.Set("Authorization", tc.authorization)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, request)
		if rec.Code != tc.status {
			t.Errorf("%s (%q): status=%d want %d", tc.path, tc.authorization, rec.Code, tc.status)
		}
	}
}
