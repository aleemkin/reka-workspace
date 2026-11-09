package auth

import (
	"github.com/aleemkin/reka/internal/auth/google"
)

// GoogleUserInfo represents the Google user profile information returned from the userinfo API.
type GoogleUserInfo = google.UserInfo

// GoogleTokens represents the OAuth tokens returned by Google's token exchange endpoint.
type GoogleTokens = google.Tokens

// GoogleClient defines the contract for interacting with Google's OAuth 2.0 endpoints.
type GoogleClient = google.Client

// HTTPGoogleClient communicates with Google's OAuth 2.0 endpoints and UserInfo API.
type HTTPGoogleClient = google.HTTPClient

// NewGoogleClient constructs a new Google OAuth API client.
func NewGoogleClient(clientID, clientSecret, redirectURL string) *HTTPGoogleClient {
	return google.NewClient(clientID, clientSecret, redirectURL)
}

// GeneratePKCE creates a secure random code verifier and its S256 code challenge.
func GeneratePKCE() (verifier, challenge string, err error) {
	return google.GeneratePKCE()
}

// GenerateRandomState generates a URL-safe cryptographically secure random state parameter.
func GenerateRandomState() (string, error) {
	return google.GenerateRandomState()
}
