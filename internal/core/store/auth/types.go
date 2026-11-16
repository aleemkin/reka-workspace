// Package auth manages persistence for users, session/API tokens, and OAuth states.
package auth

import "errors"

var ErrAmbiguousEmail = errors.New("email matches multiple accounts; select by user ID")

// User represents an authenticated Google account in Reka.
type User struct {
	ID        string `json:"id"`
	GoogleID  string `json:"google_id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	CreatedAt int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	UpdatedAt int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"`
}

// AuthToken represents a hashed bearer authentication token issued to a user.
type AuthToken struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	Name        string `json:"name"`
	TokenHash   string `json:"-"`
	TokenPrefix string `json:"token_prefix"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	ExpiresAt   *int64 `json:"expires_at,omitempty"`
	LastUsedAt  *int64 `json:"last_used_at,omitempty"`
	RevokedAt   *int64 `json:"revoked_at,omitempty"`
}

// OAuthState tracks an in-flight server-side Google OAuth 2 authorization flow.
type OAuthState struct {
	LoginIntent     string `json:"-"`
	State           string `json:"state"`
	ClientID        string `json:"client_id"`
	ClientState     string `json:"client_state"`
	ClientChallenge string `json:"client_challenge"`
	RedirectURI     string `json:"redirect_uri"`
	ClientRedirect  string `json:"client_redirect,omitempty"`
	CodeVerifier    string `json:"code_verifier"`
	CreatedAt       int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	ExpiresAt       int64  `json:"expires_at"`
}

// NativeGrant binds a single-use authorization code to one registered client and PKCE challenge.
type NativeGrant struct {
	CodeHash      string
	UserID        string
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	CreatedAt     int64 `gorm:"autoCreateTime:false"`
	ExpiresAt     int64
}
