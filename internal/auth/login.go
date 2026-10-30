package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

// LoginRequest carries parameters initiating an OAuth login flow.
type LoginRequest struct {
	Intent              string
	ClientID            string
	RedirectURI         string
	ClientState         string
	CodeChallenge       string
	CodeChallengeMethod string
}

// LoginResult contains the outcome of a completed Google OAuth login.
type LoginResult struct {
	Intent      string
	Token       string
	User        *User
	RedirectURI string
	Code        string
	ClientState string
}

func (s *Service) validateNativeLogin(req LoginRequest) error {
	challenge, decodeErr := base64.RawURLEncoding.DecodeString(req.CodeChallenge)
	if !s.registered(req.ClientID, req.RedirectURI) ||
		req.ClientState == "" ||
		len(req.ClientState) > 1024 ||
		req.CodeChallengeMethod != "S256" ||
		decodeErr != nil ||
		len(challenge) != 32 ||
		base64.RawURLEncoding.EncodeToString(challenge) != req.CodeChallenge {
		return fmt.Errorf("invalid native login parameters")
	}
	return nil
}

// InitiateLogin prepares OAuth state and returns the Google authorization URL.
func (s *Service) InitiateLogin(ctx context.Context, request LoginRequest) (authURL, state string, err error) {
	if request.Intent != "" {
		return "", "", fmt.Errorf("invalid login intent")
	}
	if request.Intent != "" && request.ClientID != "" {
		return "", "", fmt.Errorf("browser intent cannot use native client")
	}
	if s.googleClient == nil {
		return "", "", fmt.Errorf("google oauth client is not configured")
	}
	if request.ClientID != "" || request.RedirectURI != "" || request.ClientState != "" || request.CodeChallenge != "" || request.CodeChallengeMethod != "" {
		if err := s.validateNativeLogin(request); err != nil {
			return "", "", err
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
	stored := &OAuthState{
		LoginIntent:     request.Intent,
		State:           state,
		ClientRedirect:  request.RedirectURI,
		CodeVerifier:    verifier,
		ClientID:        request.ClientID,
		ClientState:     request.ClientState,
		ClientChallenge: request.CodeChallenge,
		CreatedAt:       now,
		ExpiresAt:       now + 10*60*1000,
	}
	if err := s.repo.SaveOAuthState(ctx, stored); err != nil {
		return "", "", fmt.Errorf("persisting oauth state: %w", err)
	}
	return s.googleClient.AuthCodeURL(state, challenge), state, nil
}

// CompleteGoogleLogin exchanges code for tokens, verifies profile, and provisions user session.
func (s *Service) CompleteGoogleLogin(ctx context.Context, code, state string) (*LoginResult, error) {
	if s.googleClient == nil {
		return nil, fmt.Errorf("google oauth client is not configured")
	}
	now := s.clock.Now().UnixMilli()
	stored, err := s.repo.ConsumeOAuthState(ctx, state, now)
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
	user, err := s.repo.UpsertGoogleUser(ctx, s.idGen.NewID(), info.Sub, info.Email, info.Name, info.Picture, now)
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
		err = s.repo.SaveNativeGrant(ctx, &NativeGrant{
			CodeHash:      HashToken(result.Code),
			UserID:        user.ID,
			ClientID:      stored.ClientID,
			RedirectURI:   stored.ClientRedirect,
			CodeChallenge: stored.ClientChallenge,
			CreatedAt:     now,
			ExpiresAt:     now + 60*1000,
		})
		if err != nil {
			return nil, err
		}
		result.RedirectURI, result.ClientState = stored.ClientRedirect, stored.ClientState
	} else {
		expiresAt := now + 24*60*60*1000
		result.Token, _, err = s.createTokenRecord(ctx, user.ID, "Google Login Session", &expiresAt)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// HandleGoogleCallback handles the callback redirect from Google.
func (s *Service) HandleGoogleCallback(ctx context.Context, code, state string) (string, *User, string, error) {
	result, err := s.CompleteGoogleLogin(ctx, code, state)
	if err != nil {
		return "", nil, "", err
	}
	return result.Token, result.User, result.RedirectURI, nil
}

// ExchangeNativeCode validates PKCE and authorization grant, then mints a bearer token for native apps.
func (s *Service) ExchangeNativeCode(ctx context.Context, code, clientID, redirectURI, verifier string) (string, *User, error) {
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
	user, err := s.repo.ExchangeNativeGrant(ctx, HashToken(code), clientID, redirectURI, challenge, s.clock.Now().UnixMilli(), token)
	if err != nil {
		return "", nil, err
	}
	return raw, user, nil
}
