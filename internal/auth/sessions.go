package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/model"
	"github.com/golang-jwt/jwt/v5"
)

const (
	sessionIssuer   = "reka"
	sessionAudience = "reka-obsidian"
	sessionKeySalt  = "reka/gateway/session/v1"
)

// SessionManager manages derivation of session signing keys and JWT tokens.
type SessionManager struct {
	signingKey []byte
	clock      model.Clock
}

// NewSessionManager constructs a new session manager.
func NewSessionManager(clock model.Clock) *SessionManager {
	return &SessionManager{clock: clock}
}

// Configure derives a 32-byte session HMAC key from a base64 encoded master secret.
func (sm *SessionManager) Configure(encodedKey string) error {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return fmt.Errorf("session secret must encode 32 bytes")
	}
	derive := hmac.New(sha256.New, key)
	derive.Write([]byte(sessionKeySalt))
	sm.signingKey = derive.Sum(nil)
	return nil
}

// HasSigningKey returns whether session signing is configured.
func (sm *SessionManager) HasSigningKey() bool {
	return len(sm.signingKey) > 0
}

// Sign creates a signed JWT bearer session token.
func (sm *SessionManager) Sign(userID, tokenID string, expiresAt int64) (string, error) {
	if !sm.HasSigningKey() {
		return "", fmt.Errorf("session signing is unavailable")
	}
	now := sm.clock.Now()
	claims := jwt.RegisteredClaims{
		Issuer:    sessionIssuer,
		Audience:  jwt.ClaimStrings{sessionAudience},
		Subject:   userID,
		ID:        tokenID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(time.UnixMilli(expiresAt)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(sm.signingKey)
}

// Verify validates the JWT signature and standard claims of a bearer session token.
func (sm *SessionManager) Verify(rawToken string) (*jwt.RegisteredClaims, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(rawToken, claims, func(*jwt.Token) (any, error) {
		if !sm.HasSigningKey() {
			return nil, fmt.Errorf("session signing is unavailable")
		}
		return sm.signingKey, nil
	},
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(sessionIssuer),
		jwt.WithAudience(sessionAudience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(sm.clock.Now),
	)
	if err != nil {
		return nil, fmt.Errorf("invalid session: %w", err)
	}
	return claims, nil
}
