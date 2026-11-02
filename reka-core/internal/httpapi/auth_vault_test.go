package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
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

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	db := testdb.Open(t)

	authRepo := storeAuth.NewAuthRepo(db)
	vaultRepo := knowledge.NewVaultRepo(db)
	clock := model.RealClock{}
	idGen := model.NewULIDGen()

	mockClient := &mockOAuthClient{
		email: "user_a@example.com",
		sub:   "sub_a",
		name:  "User A",
	}

	authSvc := auth.NewService(authRepo, vaultRepo, mockClient, idGen, clock)
	vaultSvc := vault.NewService(vaultRepo, clock)

	router := httpapi.NewRouter(httpapi.RouterConfig{
		ServerID:     "node_discovery_ulid_only",
		Version:      "v1.0.0",
		Logger:       logger,
		AuthService:  authSvc,
		VaultService: vaultSvc,
		StartTime:    time.Now(),
	})

	// 1. Initiate Google Login
	loginReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login", nil)
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)

	if loginRec.Code != http.StatusFound {
		t.Fatalf("expected redirect (302) from login, got %d", loginRec.Code)
	}

	redirectLocation := loginRec.Header().Get("Location")
	if redirectLocation == "" {
		t.Fatalf("missing Location header in redirect")
	}

	// 2. Simulate User A Google Callback (Direct token JSON requested)
	// We can manually mint tokens for User A and User B to test API operations cleanly
	userA, tokenA, err := authSvc.CreateUserWithToken(context.Background(), "user_a@example.com", "User A", "User A Token")
	if err != nil {
		t.Fatalf("CreateUserWithToken A: %v", err)
	}

	userB, tokenB, err := authSvc.CreateUserWithToken(context.Background(), "user_b@example.com", "User B", "User B Token")
	if err != nil {
		t.Fatalf("CreateUserWithToken B: %v", err)
	}

	doReq := func(method, path string, token string, body []byte) *httptest.ResponseRecorder {
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(method, path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 3. User A checks /api/v1/auth/me
	meRec := doReq(http.MethodGet, "/api/v1/auth/me", tokenA, nil)
	if meRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /me, got %d: %s", meRec.Code, meRec.Body.String())
	}

	// 4. User A creates Vault A
	createVaultBody, _ := json.Marshal(map[string]string{
		"vault_id": "vault_a_123",
		"name":     "User A Notes",
	})
	vaultARec := doReq(http.MethodPost, "/api/v1/vaults", tokenA, createVaultBody)
	if vaultARec.Code != http.StatusOK {
		t.Fatalf("User A create vault failed (%d): %s", vaultARec.Code, vaultARec.Body.String())
	}

	// 5. User B creates Vault B
	createVaultBBody, _ := json.Marshal(map[string]string{
		"vault_id": "vault_b_456",
		"name":     "User B Notes",
	})
	vaultBRec := doReq(http.MethodPost, "/api/v1/vaults", tokenB, createVaultBBody)
	if vaultBRec.Code != http.StatusOK {
		t.Fatalf("User B create vault failed (%d): %s", vaultBRec.Code, vaultBRec.Body.String())
	}

	// 6. User A lists vaults -> MUST ONLY CONTAIN Vault A
	listARec := doReq(http.MethodGet, "/api/v1/vaults", tokenA, nil)
	if listARec.Code != http.StatusOK {
		t.Fatalf("User A list vaults failed (%d): %s", listARec.Code, listARec.Body.String())
	}
	var listAResp struct {
		Vaults []knowledge.Vault `json:"vaults"`
	}
	_ = json.Unmarshal(listARec.Body.Bytes(), &listAResp)
	if len(listAResp.Vaults) != 1 || listAResp.Vaults[0].ID != "vault_a_123" {
		t.Fatalf("User A vault listing isolation failed: %+v", listAResp.Vaults)
	}

	// 7. User B lists vaults -> MUST ONLY CONTAIN Vault B
	listBRec := doReq(http.MethodGet, "/api/v1/vaults", tokenB, nil)
	if listBRec.Code != http.StatusOK {
		t.Fatalf("User B list vaults failed (%d): %s", listBRec.Code, listBRec.Body.String())
	}
	var listBResp struct {
		Vaults []knowledge.Vault `json:"vaults"`
	}
	_ = json.Unmarshal(listBRec.Body.Bytes(), &listBResp)
	if len(listBResp.Vaults) != 1 || listBResp.Vaults[0].ID != "vault_b_456" {
		t.Fatalf("User B vault listing isolation failed: %+v", listBResp.Vaults)
	}

	// 8. User B attempts to access Vault A -> MUST RETURN 404 (Access Denied / Isolated)
	attackRec := doReq(http.MethodGet, "/api/v1/vaults/vault_a_123", tokenB, nil)
	if attackRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when User B accesses User A's vault, got %d: %s", attackRec.Code, attackRec.Body.String())
	}

	// 9. User B attempts to mutate settings of Vault A -> MUST RETURN 404
	patchBody, _ := json.Marshal(map[string]any{"desired_retention": 0.95})
	attackPatchRec := doReq(http.MethodPatch, "/api/v1/vaults/vault_a_123/settings", tokenB, patchBody)
	if attackPatchRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when User B patches User A's vault settings, got %d", attackPatchRec.Code)
	}

	// 10. User A can access Vault A -> 200 OK
	legitRec := doReq(http.MethodGet, "/api/v1/vaults/vault_a_123", tokenA, nil)
	if legitRec.Code != http.StatusOK {
		t.Fatalf("User A accessing Vault A failed (%d): %s", legitRec.Code, legitRec.Body.String())
	}

	_ = userA
	_ = userB
}
