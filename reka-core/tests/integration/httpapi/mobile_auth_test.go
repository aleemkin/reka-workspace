package httpapi_test

import (
	"context"
	"net/http"
	"testing"
)

func TestNativeLogoutRevokesOnlyCurrentSession(t *testing.T) {
	f := newHTTPFixture(t)
	_, other, err := f.authService.CreateUserWithToken(context.Background(), "api@local", "API", "second-device")
	if err != nil {
		t.Fatal(err)
	}
	response := f.doRequest("POST", "/api/v1/auth/logout", nil, true)
	if response.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", response.Code, response.Body.String())
	}
	response = f.doRequest("GET", "/api/v1/auth/me", nil, true)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token still works: %d", response.Code)
	}
	response = requestWithToken(f.router, "GET", "/api/v1/auth/me", nil, other)
	if response.Code != http.StatusOK {
		t.Fatalf("logout revoked independent session: %d", response.Code)
	}
}
