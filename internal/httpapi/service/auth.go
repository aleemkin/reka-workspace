package service

import (
	"crypto/subtle"
	_ "embed"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
)

// OAuthStateCookie is the cookie name used to store OAuth CSRF states.
const OAuthStateCookie = "__Host-reka_oauth_state"

//go:embed templates/login_success.html
var loginSuccessPage string

var loginSuccessTemplate = template.Must(template.New("login").Parse(loginSuccessPage))

// ValidateOAuthState verifies that the returned state matches the cookie state using constant-time comparison.
func ValidateOAuthState(cookieValue, stateParam string) bool {
	if len(stateParam) > 128 || stateParam == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookieValue), []byte(stateParam)) == 1
}

// BuildClientRedirect attaches authorization code and client state query parameters to a redirect URI.
func BuildClientRedirect(redirectURI, code, state string) (string, error) {
	redirect, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	query := redirect.Query()
	query.Set("code", code)
	query.Set("state", state)
	redirect.RawQuery = query.Encode()
	return redirect.String(), nil
}

// RenderLoginSuccessHTML writes the login success web page to the response writer.
func RenderLoginSuccessHTML(w http.ResponseWriter, email, name, token string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := loginSuccessTemplate.Execute(w, struct{ Email, Name, Token string }{email, name, token}); err != nil {
		slog.Warn("writing sign-in page", "error", err)
	}
}
