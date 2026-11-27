package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserOAuthBindingAndExchangeBodyLimit(t *testing.T) {
	f := newHTTPFixture(t, httpOptions{oauth: &mockOAuthClient{sub: "subject", email: "verified@example.com"}})
	login := f.doRequest("GET", "/api/v1/auth/google/login", nil, false)
	cookies := login.Result().Cookies()
	if login.Code != http.StatusFound || len(cookies) != 1 {
		t.Fatalf("login: %d cookies=%v", login.Code, cookies)
	}
	cookie := cookies[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("insecure callback cookie: %+v", cookie)
	}
	path := "/api/v1/auth/google/callback?code=google-code&state=" + cookie.Value
	if response := f.doRequest("GET", path, nil, false); response.Code != http.StatusBadRequest {
		t.Fatalf("callback without cookie: %d", response.Code)
	}
	req := httptest.NewRequest("GET", path, nil)
	req.AddCookie(cookie)
	response := httptest.NewRecorder()
	f.router.ServeHTTP(response, req)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("credential response: %d headers=%v", response.Code, response.Header())
	}

	for _, tc := range []struct {
		body string
		code int
	}{{"{} {}", http.StatusBadRequest}, {strings.Repeat(" ", 8193), http.StatusRequestEntityTooLarge}} {
		rec := f.doRequest("POST", "/api/v1/auth/exchange", []byte(tc.body), false)
		if rec.Code != tc.code {
			t.Errorf("native exchange returned %d, want %d", rec.Code, tc.code)
		}
	}
}
