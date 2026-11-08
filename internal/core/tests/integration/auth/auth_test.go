package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	serviceAuth "github.com/aleemkin/reka/internal/core/service/auth"
	storeAuth "github.com/aleemkin/reka/internal/core/store/auth"
	storedb "github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

type mockGoogleClient struct {
	authCodeURLFunc func(state, codeChallenge string) string
	exchangeFunc    func(ctx context.Context, code, codeVerifier string) (*serviceAuth.GoogleTokens, error)
	userInfoFunc    func(ctx context.Context, accessToken string) (*serviceAuth.GoogleUserInfo, error)
}

func (m *mockGoogleClient) AuthCodeURL(state, codeChallenge string) string {
	if m.authCodeURLFunc != nil {
		return m.authCodeURLFunc(state, codeChallenge)
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + state
}

func (m *mockGoogleClient) Exchange(ctx context.Context, code, codeVerifier string) (*serviceAuth.GoogleTokens, error) {
	if m.exchangeFunc != nil {
		return m.exchangeFunc(ctx, code, codeVerifier)
	}
	return &serviceAuth.GoogleTokens{
		AccessToken: "mock-access-token",
		IDToken:     "mock-id-token",
		TokenType:   "Bearer",
		ExpiresIn:   3600,
	}, nil
}

func (m *mockGoogleClient) UserInfo(ctx context.Context, accessToken string) (*serviceAuth.GoogleUserInfo, error) {
	if m.userInfoFunc != nil {
		return m.userInfoFunc(ctx, accessToken)
	}
	return &serviceAuth.GoogleUserInfo{
		Sub:           "google-sub-999",
		Email:         "alex@example.com",
		EmailVerified: true,
		Name:          "Alex Learner",
		Picture:       "https://example.com/alex.png",
	}, nil
}

func setupTestAuthService(t *testing.T, googleClient serviceAuth.GoogleClient) (*serviceAuth.Service, *knowledge.VaultRepo, storedb.Database) {
	t.Helper()

	db := testdb.Open(t)

	t.Cleanup(func() {
		db.Close()
	})

	authRepo := storeAuth.NewAuthRepo(db)
	vaultRepo := knowledge.NewVaultRepo(db)
	clock := model.RealClock{}
	idGen := model.NewULIDGen()

	svc := serviceAuth.NewService(authRepo, vaultRepo, googleClient, idGen, clock)
	return svc, vaultRepo, db
}

func TestAuthService_GoogleOAuthFlow(t *testing.T) {
	mockGoogle := &mockGoogleClient{}
	svc, vaultRepo, _ := setupTestAuthService(t, mockGoogle)
	ctx := context.Background()

	// 1. Create an orphan vault beforehand to test auto-claiming
	if err := vaultRepo.UpsertVault(ctx, "vault_orphan", "Orphan Notes", time.Now().UnixMilli()); err != nil {
		t.Fatalf("UpsertVault orphan: %v", err)
	}

	// 2. Initiate Google Login
	authURL, state, err := svc.InitiateLogin(ctx, serviceAuth.LoginRequest{})
	if err != nil {
		t.Fatalf("InitiateGoogleLogin: %v", err)
	}
	if authURL == "" || state == "" {
		t.Fatalf("expected non-empty authURL and state")
	}

	// 3. Handle Google Callback
	rawToken, user, clientRedirect, err := svc.HandleGoogleCallback(ctx, "auth-code-123", state)
	if err != nil {
		t.Fatalf("HandleGoogleCallback: %v", err)
	}
	if rawToken == "" || user == nil {
		t.Fatalf("expected valid token and user: token=%s user=%+v", rawToken, user)
	}
	if user.Email != "alex@example.com" || user.Name != "Alex Learner" {
		t.Fatalf("unexpected user details: %+v", user)
	}
	if clientRedirect != "" {
		t.Fatalf("browser login unexpectedly redirects: %s", clientRedirect)
	}

	// 4. Authenticate Bearer Token
	authUser, err := svc.AuthenticateBearerToken(ctx, rawToken)
	if err != nil {
		t.Fatalf("AuthenticateBearerToken: %v", err)
	}
	if authUser.ID != user.ID {
		t.Fatalf("expected user ID %s, got %s", user.ID, authUser.ID)
	}

	// Login never assigns ownerless data.
	orphan, err := vaultRepo.GetVault(ctx, "vault_orphan")
	if err != nil || orphan.UserID != "" {
		t.Fatalf("ownerless vault changed: %+v %v", orphan, err)
	}
	ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: user.ID})

	// 6. Token Listing & Revocation
	tokens, err := svc.ListTokens(ctx, user.ID)
	if err != nil || len(tokens) != 1 {
		t.Fatalf("ListTokens: len=%d, err=%v", len(tokens), err)
	}

	if err := svc.RevokeToken(ctx, user.ID, tokens[0].ID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}

	// 7. Authenticate with revoked token must fail
	_, err = svc.AuthenticateBearerToken(ctx, rawToken)
	if err == nil {
		t.Fatalf("expected revoked token to fail authentication")
	}
}

func TestAuthService_CreateUserWithToken_CLI(t *testing.T) {
	svc, _, _ := setupTestAuthService(t, nil)
	ctx := context.Background()

	user, rawToken, err := svc.CreateUserWithToken(ctx, "cli-user@reka.local", "CLI Admin", "CLI Master Key")
	if err != nil {
		t.Fatalf("CreateUserWithToken: %v", err)
	}
	if user == nil || rawToken == "" {
		t.Fatalf("unexpected result: user=%+v token=%s", user, rawToken)
	}

	// Authenticate with CLI token
	authUser, err := svc.AuthenticateBearerToken(ctx, rawToken)
	if err != nil {
		t.Fatalf("AuthenticateBearerToken: %v", err)
	}
	if authUser.Email != "cli-user@reka.local" {
		t.Fatalf("unexpected email: %s", authUser.Email)
	}
}
