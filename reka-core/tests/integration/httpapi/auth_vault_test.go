package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
)

type mockOAuthClient struct {
	email string
	sub   string
	name  string
}

func (m *mockOAuthClient) AuthCodeURL(state, challenge string) string {
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + state
}

func (m *mockOAuthClient) Exchange(ctx context.Context, code, verifier string) (*auth.GoogleTokens, error) {
	return &auth.GoogleTokens{AccessToken: "mock-token", TokenType: "Bearer"}, nil
}

func (m *mockOAuthClient) UserInfo(ctx context.Context, accessToken string) (*auth.GoogleUserInfo, error) {
	return &auth.GoogleUserInfo{
		Sub:           m.sub,
		Email:         m.email,
		EmailVerified: true,
		Name:          m.name,
	}, nil
}

func TestAuthAndVaultIsolationEndToEnd(t *testing.T) {
	fixture := newHTTPFixtureWithOAuth(t, &mockOAuthClient{email: "user_a@example.com", sub: "sub_a", name: "User A"})
	login := fixture.doRequest("GET", "/api/v1/auth/google/login", nil, false)
	if login.Code != http.StatusFound || login.Header().Get("Location") == "" {
		t.Fatalf("login redirect: %d %s", login.Code, login.Body.String())
	}
	_, otherToken, err := fixture.authService.CreateUserWithToken(context.Background(), "user_b@example.com", "User B", "test")
	if err != nil {
		t.Fatal(err)
	}

	// Each user creates and lists a vault through the real router.
	for _, owner := range []struct{ name, token, vaultID string }{
		{"user A", fixture.token, "vault_a"}, {"user B", otherToken, "vault_b"},
	} {
		t.Run(owner.name, func(t *testing.T) {
			for _, route := range []struct{ method, path, body string }{
				{"GET", "/api/v1/auth/me", ""},
				{"POST", "/api/v1/vaults", `{"vault_id":"` + owner.vaultID + `","name":"Notes"}`},
			} {
				rec := requestWithToken(fixture.router, route.method, route.path, []byte(route.body), owner.token)
				if rec.Code != http.StatusOK {
					t.Fatalf("%s %s: %d %s", route.method, route.path, rec.Code, rec.Body.String())
				}
			}
			rec := requestWithToken(fixture.router, "GET", "/api/v1/vaults", nil, owner.token)
			var response struct {
				Vaults []knowledge.Vault `json:"vaults"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusOK || len(response.Vaults) != 1 || response.Vaults[0].ID != owner.vaultID {
				t.Fatalf("vault listing isolation: %d %+v", rec.Code, response.Vaults)
			}
		})
	}
	for _, scenario := range []struct {
		name, method, path, token, body string
		status                          int
	}{
		{"foreign read", "GET", "/api/v1/vaults/vault_a", otherToken, "", http.StatusNotFound},
		{"foreign settings", "PATCH", "/api/v1/vaults/vault_a/settings", otherToken, `{"desired_retention":0.95}`, http.StatusNotFound},
		{"owner read", "GET", "/api/v1/vaults/vault_a", fixture.token, "", http.StatusOK},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rec := requestWithToken(fixture.router, scenario.method, scenario.path, []byte(scenario.body), scenario.token)
			if rec.Code != scenario.status {
				t.Fatalf("status=%d want=%d: %s", rec.Code, scenario.status, rec.Body.String())
			}
		})
	}
}
