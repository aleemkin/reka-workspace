// Package middleware provides HTTP middleware handlers for the Core API.
//
// File auth_test.go tests Bearer token authentication, constant-time validation, and route exemptions.
package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aleemkin/reka/internal/core/httpapi/middleware"
)

func TestTokenAuthFailClosed(t *testing.T) {
	serverID := "01JAYZ9876543210ABCDEFGHJK"
	authMW := middleware.TokenAuth(nil)

	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success"}`))
	})

	handler := authMW(dummyHandler)

	tests := []struct {
		name           string
		path           string
		authHeader     string
		expectedStatus int
	}{
		{
			name:           "healthz exempt without token",
			path:           "/healthz",
			authHeader:     "",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "api health exempt without token",
			path:           "/api/v1/health",
			authHeader:     "",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "protected endpoint missing token",
			path:           "/api/v1/vaults",
			authHeader:     "",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "protected endpoint wrong token",
			path:           "/api/v1/vaults",
			authHeader:     "Bearer invalid-token",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "protected endpoint malformed header",
			path:           "/api/v1/vaults",
			authHeader:     serverID,
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "public server discovery ID is rejected",
			path:           "/api/v1/vaults",
			authHeader:     "Bearer " + serverID,
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.path, nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != tc.expectedStatus {
				t.Errorf("status = %d, want %d (body: %s)", rec.Code, tc.expectedStatus, rec.Body.String())
			}
		})
	}
}
