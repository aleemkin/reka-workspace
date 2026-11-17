package ai

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

type testAI struct {
	service     *Service
	ctx         context.Context
	key         *rsa.PrivateKey
	tokens      atomic.Int64
	generations atomic.Int64
	input       atomic.Int64
	response    func(http.ResponseWriter, *http.Request)
}

func fixture(t *testing.T) *testAI {
	t.Helper()
	database := testdb.Open(t)
	_, err := database.Writer().Exec(`INSERT INTO users(id,google_id,email,created_at,updated_at) VALUES('owner','google-owner','owner@example.com',1,1),('other','google-other','other@example.com',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(database, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &testAI{service: service, ctx: identity.WithPrincipal(context.Background(), identity.Principal{UserID: "owner"}), key: key}
	f.input.Store(100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/jwks.json":
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "kid": "key", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
		case "/models":
			json.NewEncoder(w).Encode(map[string]any{"models": []any{map[string]any{"slug": DefaultModel, "display_name": "Sol", "visibility": "list"}}})
		case "/responses/input_tokens":
			json.NewEncoder(w).Encode(map[string]any{"input_tokens": f.input.Load()})
		case "/api/accounts/oauth/token":
			f.tokens.Add(1)
			time.Sleep(20 * time.Millisecond)
			json.NewEncoder(w).Encode(Credentials{AccessToken: "renewed-access", RefreshToken: "renewed-refresh", ExpiresIn: 3600})
		case "/responses":
			f.generations.Add(1)
			if f.response != nil {
				f.response(w, r)
				return
			}
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Error("invalid request")
			}
			for _, name := range []string{"temperature", "max_output_tokens", "previous_response_id", "background", "metadata"} {
				if _, exists := payload[name]; exists {
					t.Errorf("forbidden subscription parameter %s", name)
				}
			}
			if payload["stream"] != true || payload["store"] != false {
				t.Error("invalid subscription stream contract")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"ok\\\":\\\"yes\\\"}\"}\n\n")
			fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"model\":\"gpt-6.1-sol\",\"usage\":{\"input_tokens\":100,\"output_tokens\":6}}}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	service.HTTP = server.Client()
	service.APIURL = server.URL
	service.AuthURL = server.URL
	return f
}
func (f *testAI) jwt(nonce string) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"key"}`))
	raw, _ := json.Marshal(map[string]any{"iss": authOrigin, "sub": "subject", "aud": "oaiapp_test", "exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "email": "test@example.com"})
	p := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(h + "." + p))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, hash[:])
	return h + "." + p + "." + base64.RawURLEncoding.EncodeToString(signature)
}
func (f *testAI) connect(t *testing.T) {
	t.Helper()
	pending, e := f.service.BeginImport(f.ctx, "Bearer reka-session", "urn:uuid:12345678-1234-4234-a234-123456789012")
	if e != nil {
		t.Fatal(e)
	}
	c := Credentials{ClientID: "oaiapp_test", AccessToken: "private-access", RefreshToken: "private-refresh", IDToken: f.jwt(pending.Nonce), Scope: "openid offline_access resource.invoke chatgpt.tokens.use.direct", ExpiresIn: 3600}
	if e = f.service.Import(f.ctx, "Bearer wrong-session", pending.ID, c); e == nil {
		t.Fatal("cross-session credential import accepted")
	}
	if e = f.service.Import(f.ctx, "Bearer reka-session", pending.ID, c); e != nil {
		t.Fatal(e)
	}
	if e = f.service.Import(f.ctx, "Bearer reka-session", pending.ID, c); e == nil {
		t.Fatal("replayed credential import accepted")
	}
}
func TestConnectionEncryptionIsolationAndRefresh(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	var encrypted []byte
	if e := f.service.DB.Reader().QueryRow(`SELECT credentials FROM ai_connections WHERE user_id='owner'`).Scan(&encrypted); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(encrypted, []byte("private-access")) || bytes.Contains(encrypted, []byte("private-refresh")) {
		t.Fatal("plaintext credentials stored")
	}
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	status, e := f.service.Status(other)
	if e != nil || status.Connected {
		t.Fatal("foreign connection exposed")
	}
	if _, e = f.service.DB.Writer().Exec(`UPDATE ai_connections SET expires_at=1 WHERE user_id='owner'`); e != nil {
		t.Fatal(e)
	}
	var group sync.WaitGroup
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			token, e := f.service.access(f.ctx, "owner")
			if e != nil || token != "renewed-access" {
				t.Errorf("refresh: %v", e)
			}
		}()
	}
	group.Wait()
	if f.tokens.Load() != 1 {
		t.Fatalf("concurrent refresh called %d times", f.tokens.Load())
	}
}
func TestTokenAdmissionEnforcesContextAndByteLimits(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	f.input.Store(367904)
	result, e := f.service.Preflight(f.ctx, "Unicode", strings.Repeat("🙂 and code x:=1\n", 3000))
	if e != nil || !result.Allowed || result.Method != "openai:input_tokens" {
		t.Fatalf("boundary: %+v %v", result, e)
	}
	f.input.Add(1)
	result, e = f.service.Preflight(f.ctx, "Unicode", "source")
	if e != nil || result.Allowed {
		t.Fatalf("over budget: %+v %v", result, e)
	}
	if _, e = f.service.Preflight(f.ctx, "huge", strings.Repeat("x", 5000001)); e == nil {
		t.Fatal("5 MB cap bypassed")
	}

}
func TestIdentityNonceAndAudienceAreRequired(t *testing.T) {
	f := fixture(t)
	if _, e := f.service.validateID(f.ctx, f.jwt("one"), "oaiapp_test", "two"); e == nil {
		t.Fatal("nonce mismatch accepted")
	}
	if _, e := f.service.validateID(f.ctx, f.jwt("one"), "foreign-client", "one"); e == nil {
		t.Fatal("audience mismatch accepted")
	}
}
