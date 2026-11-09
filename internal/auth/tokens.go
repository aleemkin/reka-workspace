// Package auth implements token hashing, bearer token authentication, and session generation.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// TokenPrefix is the standard prefix prepended to all minted API tokens.
const TokenPrefix = "rk_live_"

// AuthenticateBearerToken validates an incoming raw token string (either a signed JWT or static API token).
func (s *Service) AuthenticateBearerToken(ctx context.Context, rawToken string) (*User, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("auth service not initialized")
	}
	if rawToken == "" {
		return nil, fmt.Errorf("token is empty")
	}

	var claims *jwt.RegisteredClaims
	if strings.Count(rawToken, ".") == 2 {
		var err error
		claims, err = s.sessions.Verify(rawToken)
		if err != nil {
			return nil, fmt.Errorf("invalid session")
		}
	}
	hash := HashToken(rawToken)
	now := s.clock.Now().UnixMilli()

	user, token, err := s.repo.ValidateTokenHash(ctx, hash, now)
	if err != nil {
		return nil, fmt.Errorf("unauthorized: %w", err)
	}

	if claims != nil && (claims.ID != token.ID || (claims.Subject != "" && claims.Subject != user.ID)) {
		return nil, fmt.Errorf("invalid session identity")
	}
	return user, nil
}

// CreateAPIToken generates a new long-lived API token with the given display name for a user.
func (s *Service) CreateAPIToken(ctx context.Context, userID, name string) (rawToken string, token *AuthToken, err error) {
	if err := authorizeUser(ctx, userID); err != nil {
		return "", nil, err
	}
	if _, err := s.repo.GetUserByID(ctx, userID); err != nil {
		return "", nil, fmt.Errorf("user not found: %w", err)
	}

	return s.createTokenRecord(ctx, userID, name, nil)
}

// CreateUserWithToken creates or finds a user by email and issues a new token.
func (s *Service) CreateUserWithToken(ctx context.Context, email, name, tokenName string, expires ...int64) (user *User, rawToken string, err error) {
	now := s.clock.Now().UnixMilli()
	user, err = s.repo.GetUserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		user = &User{
			ID:        s.idGen.NewID(),
			GoogleID:  "cli_" + s.idGen.NewID(),
			Email:     email,
			Name:      name,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.repo.CreateUser(ctx, user); err != nil {
			return nil, "", fmt.Errorf("creating user: %w", err)
		}
		err = nil
	}

	if err != nil {
		return nil, "", err
	}

	var expiresAt *int64
	if len(expires) > 0 {
		expiresAt = &expires[0]
	}
	rawToken, _, err = s.createTokenRecord(ctx, user.ID, tokenName, expiresAt)
	if err != nil {
		return nil, "", fmt.Errorf("minting token: %w", err)
	}

	return user, rawToken, nil
}

// ListTokens returns all active API tokens for the given user.
func (s *Service) ListTokens(ctx context.Context, userID string) ([]*AuthToken, error) {
	if err := authorizeUser(ctx, userID); err != nil {
		return nil, err
	}
	return s.repo.ListTokensByUser(ctx, userID)
}

// RevokeToken revokes an API token belonging to the given user.
func (s *Service) RevokeToken(ctx context.Context, userID, tokenID string) error {
	if err := authorizeUser(ctx, userID); err != nil {
		return err
	}
	now := s.clock.Now().UnixMilli()
	return s.repo.RevokeToken(ctx, userID, tokenID, now)
}

func (s *Service) createTokenRecord(ctx context.Context, userID, name string, expiresAt *int64) (string, *AuthToken, error) {
	rawToken, token, err := s.newToken(userID, name, expiresAt)
	if err != nil {
		return "", nil, err
	}

	if err := s.repo.CreateToken(ctx, token); err != nil {
		return "", nil, fmt.Errorf("storing token: %w", err)
	}

	return rawToken, token, nil
}

func (s *Service) newToken(userID, name string, expiresAt *int64) (string, *AuthToken, error) {
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", nil, fmt.Errorf("generating secure token bytes: %w", err)
	}

	tokenID := s.idGen.NewID()
	rawToken := TokenPrefix + hex.EncodeToString(randomBytes)
	if s.sessions.HasSigningKey() && expiresAt != nil && strings.HasSuffix(name, "Login Session") {
		signed, err := s.sessions.Sign(userID, tokenID, *expiresAt)
		if err != nil {
			return "", nil, err
		}
		rawToken = signed
	}
	hash := HashToken(rawToken)
	now := s.clock.Now().UnixMilli()

	prefixLen := 14
	if len(rawToken) < prefixLen {
		prefixLen = len(rawToken)
	}

	token := &AuthToken{
		ID:          tokenID,
		UserID:      userID,
		Name:        name,
		TokenHash:   hash,
		TokenPrefix: rawToken[:prefixLen],
		CreatedAt:   now,
		ExpiresAt:   expiresAt,
	}

	return rawToken, token, nil
}

// HashToken computes a SHA-256 hex digest of the raw token string for secure storage.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// RevokeBearerToken validates the raw token hash and revokes it.
func (s *Service) RevokeBearerToken(ctx context.Context, raw string) error {
	user, token, err := s.repo.ValidateTokenHash(ctx, HashToken(raw), s.clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	return s.RevokeToken(ctx, user.ID, token.ID)
}
