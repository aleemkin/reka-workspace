package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	storeAuth "github.com/aleemkin/reka/internal/core/store/auth"
)

// TokenPrefix is the identifying human-readable prefix for Reka Bearer tokens.
const TokenPrefix = "rk_live_"

// AuthenticateBearerToken validates incoming raw Bearer token, returning the authenticated User.
func (s *Service) AuthenticateBearerToken(ctx context.Context, rawToken string) (*storeAuth.User, error) {
	if s == nil || s.authRepo == nil {
		return nil, fmt.Errorf("auth service not initialized")
	}
	if rawToken == "" {
		return nil, fmt.Errorf("token is empty")
	}

	hash := HashToken(rawToken)
	now := s.clock.Now().UnixMilli()

	user, _, err := s.authRepo.ValidateTokenHash(ctx, hash, now)
	if err != nil {
		return nil, fmt.Errorf("unauthorized: %w", err)
	}

	return user, nil
}

// CreateAPIToken generates a new named API token for an authenticated user.
func (s *Service) CreateAPIToken(ctx context.Context, userID, name string) (rawToken string, token *storeAuth.AuthToken, err error) {
	if err := authorizeUser(ctx, userID); err != nil {
		return "", nil, err
	}
	if _, err := s.authRepo.GetUserByID(ctx, userID); err != nil {
		return "", nil, fmt.Errorf("user not found: %w", err)
	}

	return s.createTokenRecord(ctx, userID, name, nil)
}

// CreateUserWithToken creates or finds a user by email and issues a named token (for CLI bootstrapping).
func (s *Service) CreateUserWithToken(ctx context.Context, email, name, tokenName string, expires ...int64) (user *storeAuth.User, rawToken string, err error) {
	now := s.clock.Now().UnixMilli()
	user, err = s.authRepo.GetUserByEmail(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		// Create new user
		user = &storeAuth.User{
			ID:        s.idGen.NewID(),
			GoogleID:  "cli_" + s.idGen.NewID(),
			Email:     email,
			Name:      name,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.authRepo.CreateUser(ctx, user); err != nil {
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

// ListTokens returns all active tokens for a user.
func (s *Service) ListTokens(ctx context.Context, userID string) ([]*storeAuth.AuthToken, error) {
	if err := authorizeUser(ctx, userID); err != nil {
		return nil, err
	}
	return s.authRepo.ListTokensByUser(ctx, userID)
}

// RevokeToken revokes an active token.
func (s *Service) RevokeToken(ctx context.Context, userID, tokenID string) error {
	if err := authorizeUser(ctx, userID); err != nil {
		return err
	}
	now := s.clock.Now().UnixMilli()
	return s.authRepo.RevokeToken(ctx, userID, tokenID, now)
}

func (s *Service) createTokenRecord(ctx context.Context, userID, name string, expiresAt *int64) (string, *storeAuth.AuthToken, error) {
	rawToken, token, err := s.newToken(userID, name, expiresAt)
	if err != nil {
		return "", nil, err
	}

	if err := s.authRepo.CreateToken(ctx, token); err != nil {
		return "", nil, fmt.Errorf("storing token: %w", err)
	}

	return rawToken, token, nil
}

func (s *Service) newToken(userID, name string, expiresAt *int64) (string, *storeAuth.AuthToken, error) {
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", nil, fmt.Errorf("generating secure token bytes: %w", err)
	}

	rawToken := TokenPrefix + hex.EncodeToString(randomBytes)
	hash := HashToken(rawToken)
	now := s.clock.Now().UnixMilli()

	token := &storeAuth.AuthToken{
		ID:          s.idGen.NewID(),
		UserID:      userID,
		Name:        name,
		TokenHash:   hash,
		TokenPrefix: rawToken[:14],
		CreatedAt:   now,
		ExpiresAt:   expiresAt,
	}

	return rawToken, token, nil
}

// HashToken computes the SHA-256 hexadecimal hash of a token.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// RevokeBearerToken signs out this client without affecting another device's tokens.
func (s *Service) RevokeBearerToken(ctx context.Context, raw string) error {
	user, token, err := s.authRepo.ValidateTokenHash(ctx, HashToken(raw), s.clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	return s.RevokeToken(ctx, user.ID, token.ID)
}
