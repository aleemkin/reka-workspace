package auth_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth"
	storeAuth "github.com/aleemkin/reka/internal/auth/postgres"
	"github.com/aleemkin/reka/internal/model"
	storedb "github.com/aleemkin/reka/internal/platform/postgres/db"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

type loginClock struct{ time.Time }

func (c *loginClock) Now() time.Time { return c.Time }

func nativeGrant(t *testing.T) (*auth.Service, storedb.Database, *loginClock, string, string) {
	t.Helper()
	database := testdb.Open(t)
	clock := &loginClock{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	svc := auth.NewService(storeAuth.NewAuthRepo(database), &mockGoogleClient{}, model.NewULIDGen(), clock)
	if err := svc.SetNativeClients([]auth.NativeClient{{ClientID: "desktop", RedirectURIs: []string{"reka://auth/callback"}}}); err != nil {
		t.Fatal(err)
	}
	verifier, challenge, err := auth.GeneratePKCE()
	if err != nil {
		t.Fatal(err)
	}
	_, state, err := svc.InitiateLogin(context.Background(), auth.LoginRequest{ClientID: "desktop", RedirectURI: "reka://auth/callback", ClientState: "client-csrf", CodeChallenge: challenge, CodeChallengeMethod: "S256"})
	if err != nil {
		t.Fatal(err)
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
	if hash == result.Code || hash != auth.HashToken(result.Code) {
		t.Fatal("native code was not hashed at rest")
	}
	var tokens int
	if err := database.Reader().QueryRow(`SELECT COUNT(*) FROM auth_tokens`).Scan(&tokens); err != nil || tokens != 0 {
		t.Fatalf("token minted before exchange: %d %v", tokens, err)
	}
	return svc, database, clock, result.Code, verifier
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
	for range 4 {
		wg.Go(func() {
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
		})
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("expected one exchange, got %d", successes.Load())
	}
}

func TestNativeGrantExpiryAndAtomicTokenFailure(t *testing.T) {
	t.Run("expiry", func(t *testing.T) {
		svc, _, clock, code, verifier := nativeGrant(t)
		clock.Time = clock.Add(time.Minute)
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
	svc, database := setupTestAuthService(t, &mockGoogleClient{})
	ctx := context.Background()
	_, state, err := svc.InitiateLogin(ctx, auth.LoginRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, _, _, err := svc.HandleGoogleCallback(ctx, "code", state); err == nil {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("state consumed %d times", successes.Load())
	}
	repo := storeAuth.NewAuthRepo(database)
	for _, subject := range []string{"first", "second"} {
		if _, err := repo.UpsertGoogleUser(ctx, "user-"+subject, subject, "same@example.com", "", "", 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.GetUserByEmail(ctx, "same@example.com"); !errors.Is(err, storeAuth.ErrAmbiguousEmail) {
		t.Fatalf("ambiguously identified Google user: %v", err)
	}
}

func TestGoogleRequiresVerifiedEmail(t *testing.T) {
	mock := &mockGoogleClient{userInfoFunc: func(context.Context, string) (*auth.GoogleUserInfo, error) {
		return &auth.GoogleUserInfo{Sub: "sub", Email: "unverified@example.com"}, nil
	}}
	svc, _ := setupTestAuthService(t, mock)
	_, state, err := svc.InitiateLogin(context.Background(), auth.LoginRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.HandleGoogleCallback(context.Background(), "code", state); err == nil {
		t.Fatal("unverified email accepted")
	}

}
