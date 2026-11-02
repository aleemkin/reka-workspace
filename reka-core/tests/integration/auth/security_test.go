package auth_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	serviceAuth "github.com/aleemkin/reka-core/internal/service/auth"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	storedb "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/testkit/fakes"
)

func nativeGrant(t *testing.T) (*serviceAuth.Service, storedb.Database, *fakes.FakeClock, string, string) {
	t.Helper()
	_, vaults, database := setupTestAuthService(t, &mockGoogleClient{})
	clock := fakes.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	svc := serviceAuth.NewService(storeAuth.NewAuthRepo(database), vaults, &mockGoogleClient{}, model.NewULIDGen(), clock)
	if err := svc.SetNativeClients([]serviceAuth.NativeClient{{ClientID: "desktop", RedirectURIs: []string{"reka://auth/callback"}}}); err != nil {
		t.Fatal(err)
	}
	verifier, challenge, err := serviceAuth.GeneratePKCE()
	if err != nil {
		t.Fatal(err)
	}
	_, state, err := svc.InitiateLogin(context.Background(), serviceAuth.LoginRequest{ClientID: "desktop", RedirectURI: "reka://auth/callback", ClientState: "client-csrf", CodeChallenge: challenge, CodeChallengeMethod: "S256"})
	if err != nil {
		t.Fatal(err)
	}
	var googleVerifier, nativeChallenge string
	if err := database.Reader().QueryRow("SELECT code_verifier, client_challenge FROM oauth_states WHERE state = $1", state).Scan(&googleVerifier, &nativeChallenge); err != nil {
		t.Fatal(err)
	}
	if googleVerifier == verifier || nativeChallenge != challenge {
		t.Fatal("Google and native PKCE bindings were mixed")
	}
	result, err := svc.CompleteGoogleLogin(context.Background(), "google-code", state)
	if err != nil {
		t.Fatal(err)
	}
	if result.Token != "" || result.Code == "" || result.ClientState != "client-csrf" {
		t.Fatalf("unexpected native result: %+v", result)
	}
	var hash string
	if err := database.Reader().QueryRow(`SELECT code_hash FROM native_auth_grants`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash == result.Code || hash != serviceAuth.HashToken(result.Code) {
		t.Fatal("native code was not hashed at rest")
	}
	var tokens int
	if err := database.Reader().QueryRow(`SELECT COUNT(*) FROM auth_tokens`).Scan(&tokens); err != nil || tokens != 0 {
		t.Fatalf("token minted before exchange: %d %v", tokens, err)
	}
	return svc, database, clock, result.Code, verifier
}

func TestTokenServicesRequireMatchingPrincipal(t *testing.T) {
	svc, _, _ := setupTestAuthService(t, nil)
	u1, _, err := svc.CreateUserWithToken(context.Background(), "owner@local", "Owner", "first")
	if err != nil {
		t.Fatal(err)
	}
	u2, _, err := svc.CreateUserWithToken(context.Background(), "other@local", "Other", "second")
	if err != nil {
		t.Fatal(err)
	}
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: u1.ID})
	if _, err := svc.ListTokens(context.Background(), u1.ID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("missing principal: %v", err)
	}
	if _, err := svc.ListTokens(owner, u2.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign token list: %v", err)
	}
	if _, _, err := svc.CreateAPIToken(owner, u2.ID, "injected"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign API token issuance: %v", err)
	}
	if err := svc.RevokeToken(owner, u2.ID, "missing"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign token revocation: %v", err)
	}
}

func TestExpiredLoginStateAndGrantCleanupIsBounded(t *testing.T) {
	svc, database, clock, _, _ := nativeGrant(t)
	repo := storeAuth.NewAuthRepo(database)
	now := clock.Now().UnixMilli()
	for _, state := range []string{"expired-one", "expired-two", "live"} {
		expires := now - 1
		if state == "live" {
			expires = now + 600000
		}
		if err := repo.SaveOAuthState(context.Background(), &storeAuth.OAuthState{State: state, CreatedAt: now - 1000, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.PruneExpired(context.Background(), now, 1); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := database.Reader().QueryRow(`SELECT COUNT(*) FROM oauth_states`).Scan(&remaining); err != nil || remaining != 2 {
		t.Fatalf("bounded state cleanup: %d %v", remaining, err)
	}
	clock.Advance(61 * time.Second)
	if err := svc.PruneExpired(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := database.Reader().QueryRow(`SELECT COUNT(*) FROM native_auth_grants`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expired grant retained: %d %v", remaining, err)
	}
	if _, err := repo.ConsumeOAuthState(context.Background(), "live", clock.Now().UnixMilli()); err != nil {
		t.Fatalf("live state removed: %v", err)
	}
}

func TestNativeLoginRequiresExactRegistrationAndS256(t *testing.T) {
	svc, _, _ := setupTestAuthService(t, &mockGoogleClient{})
	if err := svc.SetNativeClients([]serviceAuth.NativeClient{{ClientID: "native", RedirectURIs: []string{"reka://auth/callback"}}}); err != nil {
		t.Fatal(err)
	}
	_, challenge, err := serviceAuth.GeneratePKCE()
	if err != nil {
		t.Fatal(err)
	}
	valid := serviceAuth.LoginRequest{ClientID: "native", RedirectURI: "reka://auth/callback", ClientState: "client-state", CodeChallenge: challenge, CodeChallengeMethod: "S256"}
	for _, change := range []func(*serviceAuth.LoginRequest){
		func(r *serviceAuth.LoginRequest) { r.RedirectURI = "reka://auth/callback/other" },
		func(r *serviceAuth.LoginRequest) { r.ClientID = "unregistered" },
		func(r *serviceAuth.LoginRequest) { r.ClientState = "" },
		func(r *serviceAuth.LoginRequest) { r.CodeChallengeMethod = "plain" },
		func(r *serviceAuth.LoginRequest) { r.CodeChallenge = "invalid" },
	} {
		request := valid
		change(&request)
		if _, _, err := svc.InitiateLogin(context.Background(), request); err == nil {
			t.Fatalf("invalid native login accepted: %+v", request)
		}
	}
	if _, _, err := svc.InitiateLogin(context.Background(), valid); err != nil {
		t.Fatalf("valid native login rejected: %v", err)
	}
}

func TestNativePKCEBindingAndConcurrentSingleUse(t *testing.T) {
	svc, _, _, code, verifier := nativeGrant(t)
	ctx := context.Background()
	for _, req := range []struct{ client, redirect, verifier string }{
		{"desktop", "reka://evil", verifier},
		{"other", "reka://auth/callback", verifier},
		{"desktop", "reka://auth/callback", verifier + "x"},
	} {
		if _, _, err := svc.ExchangeNativeCode(ctx, code, req.client, req.redirect, req.verifier); err == nil {
			t.Fatal("mismatched grant accepted")
		}
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, user, err := svc.ExchangeNativeCode(ctx, code, "desktop", "reka://auth/callback", verifier)
			if err == nil {
				successes.Add(1)
				if token == "" || user == nil {
					t.Error("successful exchange missing credential")
				}
				if _, err := svc.AuthenticateBearerToken(ctx, token); err != nil {
					t.Errorf("persisted bearer invalid: %v", err)
				}
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("expected one exchange, got %d", successes.Load())
	}
}

func TestNativeGrantExpiryAndAtomicTokenFailure(t *testing.T) {
	t.Run("expiry", func(t *testing.T) {
		svc, _, clock, code, verifier := nativeGrant(t)
		clock.Advance(60 * time.Second)
		if _, _, err := svc.ExchangeNativeCode(context.Background(), code, "desktop", "reka://auth/callback", verifier); err == nil {
			t.Fatal("expired code accepted")
		}
	})
	t.Run("token insert rollback", func(t *testing.T) {
		svc, database, _, code, verifier := nativeGrant(t)
		if _, err := database.Writer().Exec(`CREATE FUNCTION reject_native_token_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test token failure'; END $$; CREATE TRIGGER reject_native_token BEFORE INSERT ON auth_tokens FOR EACH ROW EXECUTE FUNCTION reject_native_token_fn()`); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.ExchangeNativeCode(context.Background(), code, "desktop", "reka://auth/callback", verifier); err == nil {
			t.Fatal("expected token insertion failure")
		}
		if _, err := database.Writer().Exec(`DROP TRIGGER reject_native_token ON auth_tokens`); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.ExchangeNativeCode(context.Background(), code, "desktop", "reka://auth/callback", verifier); err != nil {
			t.Fatalf("failed exchange consumed code: %v", err)
		}
	})
}

func TestOAuthStateAtomicReplayAndIdentity(t *testing.T) {
	svc, _, database := setupTestAuthService(t, &mockGoogleClient{})
	ctx := context.Background()
	if _, _, err := svc.InitiateGoogleLogin(ctx, "obsidian://callback"); err == nil {
		t.Fatal("legacy token redirect accepted")
	}
	_, state, err := svc.InitiateGoogleLogin(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, _, err := svc.HandleGoogleCallback(ctx, "code", state); err == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("state consumed %d times", successes.Load())
	}
	repo := storeAuth.NewAuthRepo(database)
	u1, err := repo.UpsertGoogleUser(ctx, "google-first", "subject-first", "same@example.com", "", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	u2, err := repo.UpsertGoogleUser(ctx, "google-second", "subject-second", "same@example.com", "", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if u1.ID == u2.ID {
		t.Fatal("different Google subjects merged by email")
	}
	if _, err := repo.GetUserByEmail(ctx, "same@example.com"); !errors.Is(err, storeAuth.ErrAmbiguousEmail) {
		t.Fatalf("ambiguous email accepted: %v", err)
	}
}

func TestGoogleRequiresVerifiedEmailAndSessionExpiry(t *testing.T) {
	mock := &mockGoogleClient{userInfoFunc: func(context.Context, string) (*serviceAuth.GoogleUserInfo, error) {
		return &serviceAuth.GoogleUserInfo{Sub: "sub", Email: "unverified@example.com"}, nil
	}}
	svc, _, database := setupTestAuthService(t, mock)
	_, state, err := svc.InitiateGoogleLogin(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.HandleGoogleCallback(context.Background(), "code", state); err == nil {
		t.Fatal("unverified email accepted")
	}
	mock.userInfoFunc = nil
	_, state, err = svc.InitiateGoogleLogin(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.HandleGoogleCallback(context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	var created, expires int64
	if err := database.Reader().QueryRow(`SELECT created_at, expires_at FROM auth_tokens`).Scan(&created, &expires); err != nil {
		t.Fatal(err)
	}
	if delta := expires - created; delta < 24*60*60*1000-1000 || delta > 24*60*60*1000 {
		t.Fatalf("session lifetime: %d ms", delta)
	}
}
