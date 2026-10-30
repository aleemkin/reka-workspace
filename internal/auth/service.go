// Package auth implements user identity management, Google OAuth PKCE, and native client verification.
package auth

import (
	"context"
	"log/slog"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/model"
)

// Service provides user authentication, token issuance, and native client validation.
type Service struct {
	repo          Repository
	googleClient  GoogleClient
	idGen         model.IDGen
	clock         model.Clock
	sessions      *SessionManager
	nativeClients *NativeClientRegistry
}

// NewService constructs a new authentication service.
func NewService(
	repo Repository,
	googleClient GoogleClient,
	idGen model.IDGen,
	clock model.Clock,
) *Service {
	return &Service{
		repo:          repo,
		googleClient:  googleClient,
		idGen:         idGen,
		clock:         clock,
		sessions:      NewSessionManager(clock),
		nativeClients: NewNativeClientRegistry(),
	}
}

// SetNativeClients configures allowed client IDs and authorized redirect URIs for native apps.
func (s *Service) SetNativeClients(clients []NativeClient) error {
	return s.nativeClients.SetClients(clients)
}

func (s *Service) registered(clientID, redirectURI string) bool {
	return s.nativeClients.IsRegistered(clientID, redirectURI)
}

// ConfigureSessions initializes HMAC key derivation for session token signing.
func (s *Service) ConfigureSessions(encodedKey string) error {
	return s.sessions.Configure(encodedKey)
}

// PruneExpired cleans up expired OAuth states and native grants up to a limit.
func (s *Service) PruneExpired(ctx context.Context) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.PruneExpired(ctx, s.clock.Now().UnixMilli(), 256)
}

func (s *Service) pruneExpired(ctx context.Context, now int64) {
	if s.repo == nil {
		return
	}
	if err := s.repo.PruneExpired(ctx, now, 128); err != nil {
		slog.WarnContext(ctx, "authentication expiry cleanup failed", "operation", "auth.cleanup")
	}
}

func authorizeUser(ctx context.Context, userID string) error {
	p, err := identity.Require(ctx)
	if err != nil {
		return err
	}
	if p.UserID != userID {
		return identity.ErrNotFound
	}
	return nil
}
