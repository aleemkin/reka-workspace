package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// Service coordinates Google OAuth 2 authentication flows, user identity,
// and token minting/revocation.
type Service struct {
	authRepo      *storeAuth.AuthRepo
	googleClient  GoogleClient
	idGen         model.IDGen
	clock         model.Clock
	nativeClients map[string]map[string]bool
}

// NewService constructs a new auth Service.
func NewService(
	authRepo *storeAuth.AuthRepo,
	vaultRepo *knowledge.VaultRepo,
	googleClient GoogleClient,
	idGen model.IDGen,
	clock model.Clock,
) *Service {
	return &Service{
		authRepo:     authRepo,
		googleClient: googleClient,
		idGen:        idGen,
		clock:        clock,
	}
}

// NativeClient is an operator-registered public native OAuth client.
type NativeClient struct {
	ClientID     string   `json:"client_id"`
	RedirectURIs []string `json:"redirect_uris"`
}

// SetNativeClients validates and replaces the startup-only native client registry.
func (s *Service) SetNativeClients(clients []NativeClient) error {
	registry := make(map[string]map[string]bool)
	for _, client := range clients {
		if strings.TrimSpace(client.ClientID) == "" || len(client.RedirectURIs) == 0 {
			return fmt.Errorf("native client requires an ID and redirect URIs")
		}
		if _, duplicate := registry[client.ClientID]; duplicate {
			return fmt.Errorf("duplicate native client ID")
		}
		redirects := make(map[string]bool)
		for _, redirect := range client.RedirectURIs {
			u, err := url.Parse(redirect)
			if err != nil || u.Scheme == "" || u.Fragment != "" || u.RawQuery != "" || u.User != nil || redirect == "" {
				return fmt.Errorf("native redirect URI must be absolute, without credentials, query, or fragment")
			}
			if u.Opaque != "" || u.Scheme == "file" || (u.Host == "" && u.Path == "") {
				return fmt.Errorf("native redirect URI must use a hierarchical app URI or HTTP(S)")
			}
			if (u.Scheme == "http" || u.Scheme == "https") && u.Host == "" {
				return fmt.Errorf("native HTTP(S) redirect requires a host")
			}
			if u.Scheme == "http" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
				return fmt.Errorf("native HTTP redirect must use loopback IP")
			}
			redirects[redirect] = true
		}
		registry[client.ClientID] = redirects
	}
	s.nativeClients = registry
	return nil
}

func (s *Service) registered(clientID, redirectURI string) bool {
	return s.nativeClients[clientID][redirectURI]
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

// PruneExpired may also be called by a local maintenance loop; it is bounded.
func (s *Service) PruneExpired(ctx context.Context) error {
	return s.authRepo.PruneExpired(ctx, s.clock.Now().UnixMilli(), 256)
}

func (s *Service) pruneExpired(ctx context.Context, now int64) {
	if err := s.authRepo.PruneExpired(ctx, now, 128); err != nil {
		slog.WarnContext(ctx, "authentication expiry cleanup failed", "operation", "auth.cleanup")
	}
}
