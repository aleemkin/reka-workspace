package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

// TokenPrefix is the identifying human-readable prefix for Reka Bearer tokens.
const TokenPrefix = "rk_live_"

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

// LoginRequest describes either browser login (all fields empty) or registered native login.
type LoginRequest struct {
	Intent              string
	ClientID            string
	RedirectURI         string
	ClientState         string
	CodeChallenge       string
	CodeChallengeMethod string
}

func (s *Service) registered(clientID, redirectURI string) bool {
	return s.nativeClients[clientID][redirectURI]
}

// InitiateGoogleLogin starts a browser login. Arbitrary token-forwarding redirects are rejected.
func (s *Service) InitiateGoogleLogin(ctx context.Context, legacyRedirect string) (string, string, error) {
	if legacyRedirect != "" {
		return "", "", fmt.Errorf("legacy redirects are not supported")
	}
	return s.InitiateLogin(ctx, LoginRequest{})
}

// InitiateLogin records independent Google PKCE and native-client PKCE bindings.
func (s *Service) InitiateLogin(ctx context.Context, request LoginRequest) (authURL, state string, err error) {
	if request.Intent != "" && request.Intent != "billing" {
		return "", "", fmt.Errorf("invalid login intent")
	}
	if request.Intent != "" && request.ClientID != "" {
		return "", "", fmt.Errorf("browser intent cannot use native client")
	}
	if s.googleClient == nil {
		return "", "", fmt.Errorf("google oauth client is not configured")
	}
	if request.ClientID != "" || request.RedirectURI != "" || request.ClientState != "" || request.CodeChallenge != "" || request.CodeChallengeMethod != "" {
		challenge, decodeErr := base64.RawURLEncoding.DecodeString(request.CodeChallenge)
		if !s.registered(request.ClientID, request.RedirectURI) || request.ClientState == "" || len(request.ClientState) > 1024 || request.CodeChallengeMethod != "S256" || decodeErr != nil || len(challenge) != 32 || base64.RawURLEncoding.EncodeToString(challenge) != request.CodeChallenge {
			return "", "", fmt.Errorf("invalid native login parameters")
		}
	}
	state, err = GenerateRandomState()
	if err != nil {
		return "", "", err
	}
	verifier, challenge, err := GeneratePKCE()
	if err != nil {
		return "", "", err
	}
	now := s.clock.Now().UnixMilli()
	s.pruneExpired(ctx, now)
	stored := &storeAuth.OAuthState{LoginIntent: request.Intent, State: state, ClientRedirect: request.RedirectURI, CodeVerifier: verifier, ClientID: request.ClientID, ClientState: request.ClientState, ClientChallenge: request.CodeChallenge, CreatedAt: now, ExpiresAt: now + 10*60*1000}
	if err := s.authRepo.SaveOAuthState(ctx, stored); err != nil {
		return "", "", fmt.Errorf("persisting oauth state: %w", err)
	}
	return s.googleClient.AuthCodeURL(state, challenge), state, nil
}

type LoginResult struct {
	Intent      string
	Token       string
	User        *storeAuth.User
	RedirectURI string
	Code        string
	ClientState string
}

// CompleteGoogleLogin consumes browser-bound state and requires verified Google identity.
func (s *Service) CompleteGoogleLogin(ctx context.Context, code, state string) (*LoginResult, error) {
	if s.googleClient == nil {
		return nil, fmt.Errorf("google oauth client is not configured")
	}
	now := s.clock.Now().UnixMilli()
	stored, err := s.authRepo.ConsumeOAuthState(ctx, state, now)
	if err != nil {
		return nil, err
	}
	tokens, err := s.googleClient.Exchange(ctx, code, stored.CodeVerifier)
	if err != nil {
		return nil, fmt.Errorf("exchanging google code: %w", err)
	}
	info, err := s.googleClient.UserInfo(ctx, tokens.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("fetching google profile: %w", err)
	}
	if info.Sub == "" || info.Email == "" || !info.EmailVerified {
		return nil, fmt.Errorf("google profile requires a verified email and subject")
	}
	user, err := s.authRepo.UpsertGoogleUser(ctx, s.idGen.NewID(), info.Sub, info.Email, info.Name, info.Picture, now)
	if err != nil {
		return nil, err
	}
	now = s.clock.Now().UnixMilli()
	result := &LoginResult{User: user, Intent: stored.LoginIntent}
	if stored.ClientID != "" {
		if !s.registered(stored.ClientID, stored.ClientRedirect) {
			return nil, fmt.Errorf("native client registration is no longer valid")
		}
		result.Code, err = GenerateRandomState()
		if err != nil {
			return nil, err
		}
		err = s.authRepo.SaveNativeGrant(ctx, &storeAuth.NativeGrant{CodeHash: HashToken(result.Code), UserID: user.ID, ClientID: stored.ClientID, RedirectURI: stored.ClientRedirect, CodeChallenge: stored.ClientChallenge, CreatedAt: now, ExpiresAt: now + 60*1000})
		if err != nil {
			return nil, err
		}
		result.RedirectURI, result.ClientState = stored.ClientRedirect, stored.ClientState
	} else if stored.LoginIntent != "billing" {
		expiresAt := now + 24*60*60*1000
		result.Token, _, err = s.createTokenRecord(ctx, user.ID, "Google Login Session", &expiresAt)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// HandleGoogleCallback preserves the browser-service API; native callers use CompleteGoogleLogin.
func (s *Service) HandleGoogleCallback(ctx context.Context, code, state string) (string, *storeAuth.User, string, error) {
	result, err := s.CompleteGoogleLogin(ctx, code, state)
	if err != nil {
		return "", nil, "", err
	}
	return result.Token, result.User, result.RedirectURI, nil
}

// ExchangeNativeCode atomically consumes a client-bound PKCE grant and persists a 24-hour token.
func (s *Service) ExchangeNativeCode(ctx context.Context, code, clientID, redirectURI, verifier string) (string, *storeAuth.User, error) {
	if !s.registered(clientID, redirectURI) || len(code) != 32 || len(verifier) < 43 || len(verifier) > 128 {
		return "", nil, fmt.Errorf("invalid native authorization grant")
	}
	for _, c := range verifier {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", c)) {
			return "", nil, fmt.Errorf("invalid PKCE verifier")
		}
	}
	hash := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	expires := s.clock.Now().UnixMilli() + 24*60*60*1000
	raw, token, err := s.newToken("", "Native Login Session", &expires)
	if err != nil {
		return "", nil, err
	}
	s.pruneExpired(ctx, s.clock.Now().UnixMilli())
	user, err := s.authRepo.ExchangeNativeGrant(ctx, HashToken(code), clientID, redirectURI, challenge, s.clock.Now().UnixMilli(), token)
	if err != nil {
		return "", nil, err
	}
	return raw, user, nil
}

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
func (s *Service) CreateUserWithToken(ctx context.Context, email, name, tokenName string) (user *storeAuth.User, rawToken string, err error) {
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

	rawToken, _, err = s.createTokenRecord(ctx, user.ID, tokenName, nil)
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
