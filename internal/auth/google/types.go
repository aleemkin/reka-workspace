package google

import "context"

// UserInfo represents the Google user profile information returned from the userinfo API.
type UserInfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// Tokens represents the OAuth tokens returned by Google's token exchange endpoint.
type Tokens struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

// Client defines the contract for interacting with Google's OAuth 2.0 endpoints.
type Client interface {
	AuthCodeURL(state, codeChallenge string) string
	Exchange(ctx context.Context, code, codeVerifier string) (*Tokens, error)
	UserInfo(ctx context.Context, accessToken string) (*UserInfo, error)
}
