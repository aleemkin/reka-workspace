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
	"errors"
	"fmt"
	taskruntime "github.com/aleemkin/reka/internal/learning/tasks/runtime"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/learning/tasks/extract"
)

type testAI struct {
	service     *Service
	ctx         context.Context
	key         *rsa.PrivateKey
	tokens      atomic.Int64
	generations atomic.Int64
	input       atomic.Int64
	incomplete  atomic.Bool
	response    func(http.ResponseWriter, *http.Request)
	window      atomic.Int64
	countStatus atomic.Int64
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
			json.NewEncoder(w).Encode(map[string]any{"models": []any{map[string]any{"slug": DefaultModel, "display_name": "Sol", "visibility": "list", "context_window": f.window.Load()}}})
		case "/responses/input_tokens":
			if status := f.countStatus.Load(); status != 0 {
				w.WriteHeader(int(status))
				fmt.Fprint(w, `{"error":{"code":"invalid_api_key"}}`)
				return
			}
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
			if f.incomplete.Load() {
				fmt.Fprint(w, "data: {\"type\":\"response.incomplete\"}\n\n")
				return
			}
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
func TestTokenAdmissionCountsCompleteRequestAndCap(t *testing.T) {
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
	if _, ok := ProfileFor("unknown-model"); ok {
		t.Fatal("unprofiled model allowed")
	}
	n, e := CountText("hello world")
	if e != nil || n != 2 {
		t.Fatalf("tokenizer count %d %v", n, e)
	}
}
func TestCompletedStreamCheckpointAndIncompleteRejection(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	setting := Setting{DefaultModel, "low"}
	messages := []Message{{"user", "check"}}
	for i := 0; i < 2; i++ {
		out, _, e := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "same-operation", true, nil)
		if e != nil || out.Text != `{"ok":"yes"}` {
			t.Fatalf("generation: %+v %v", out, e)
		}
	}
	if f.generations.Load() != 1 {
		t.Fatal("completed call repeated after checkpoint")
	}
	f.incomplete.Store(true)
	if _, _, e := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "incomplete", true, nil); e == nil {
		t.Fatal("partial output accepted")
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
func TestExpiredChatInvisibleAndNoForeignReads(t *testing.T) {
	f := fixture(t)
	// Create a source concept through real tables to exercise ownership and expiry.
	_, e := f.service.DB.Writer().Exec(`INSERT INTO vaults(id,name,user_id,created_at) VALUES('v','Vault','owner',1);INSERT INTO notes(id,vault_id,path,title,lifecycle,last_seen_at,updated_at) VALUES('n','v','note.md','Note','active',1,1);INSERT INTO concepts(id,note_id,key,status,position,created_at,updated_at) VALUES('c','n','key','active',0,1,1);INSERT INTO chat_threads(id,user_id,concept_id,context,created_at,expires_at) VALUES('expired','owner','c','private',1,2)`)
	if e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	f.service.Register(mux)
	r := httptest.NewRequest("GET", "/api/v1/chats/expired", nil).WithContext(f.ctx)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("expired chat visible: %d", w.Code)
	}
	_, e = f.service.DB.Writer().Exec(`UPDATE chat_threads SET expires_at=$1`, time.Now().Add(time.Hour).UnixMilli())
	if e != nil {
		t.Fatal(e)
	}
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/chats/expired", nil).WithContext(other))
	if w.Code != 404 {
		t.Fatal("foreign chat visible")
	}
}

func TestSourceBlocksPreserveUnicodeCodeAndOversizedLines(t *testing.T) {
	source := "# SSH\n\n```sh\nprintf " + strings.Repeat("界🙂 /etc/ssh/sshd_config && ", 1800) + "\n```\n\nEnd.\n"
	blocks := sourceBlocks(source)
	if strings.Join(blocks, "") != source {
		t.Fatal("batch splitting modified source evidence")
	}
	if len(blocks) < 3 {
		t.Fatal("oversized code line was not split")
	}
	for _, block := range blocks {
		n, err := CountText(block)
		if err != nil || n > 6000 {
			t.Fatalf("oversized block: %d %v", n, err)
		}
	}
}
func TestModelCapacityIsRecheckedAndValidationCached(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	for i := 0; i < 2; i++ {
		if err := f.service.SaveSetting(f.ctx, "study", Setting{DefaultModel, "low"}); err != nil {
			t.Fatal(err)
		}
	}
	if f.generations.Load() != 1 {
		t.Fatal("verified selection was probed again")
	}
	f.window.Store(128100)
	result, err := f.service.Preflight(f.ctx, "source", "SSH evidence")
	if err != nil || result.Allowed || result.ContextTokens != 128100 {
		t.Fatalf("changed route limit ignored: %+v %v", result, err)
	}
}
func TestLargeDocumentRequiresCompleteCoverage(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	source := strings.Repeat("SSH verifies server identity before sending authentication.\n\n", 2500)
	f.response = func(w http.ResponseWriter, r *http.Request) {
		// The outline deliberately omits the final evidence blocks.
		output := `{"spans":[{"start":0,"end":1,"subject":"SSH"}]}`
		delta, _ := json.Marshal(map[string]string{"type": "response.output_text.delta", "delta": output})
		fmt.Fprintf(w, "data: %s\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"model\":\"gpt-6.1-sol\"}}\n\n", delta)
	}
	ctx := invocation.WithIdentity(f.ctx, invocation.Identity{TenantID: "owner", OperationID: "extract:revision", JobID: "coverage"})
	result, err := f.service.extractDocument(ctx, "SSH", source, nil)
	if err == nil || result != nil {
		t.Fatal("partial outline admitted for reconciliation")
	}
	if f.generations.Load() != 1 {
		t.Fatal("extraction dispatched before coverage validation")
	}
}

func TestCompletedCheckpointDoesNotRequireProviderAccess(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	setting := Setting{DefaultModel, "low"}
	messages := []Message{{"user", "JSON check"}}
	first, _, err := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "commit-retry", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.service.Disconnect(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.service.APIURL = "http://127.0.0.1:1"
	replay, _, err := f.service.complete(f.ctx, "owner", setting, "JSON", messages, "commit-retry", true, nil)
	if err != nil || replay != first || f.generations.Load() != 1 {
		t.Fatalf("checkpoint retry contacted provider: %+v %v", replay, err)
	}
}

func TestStreamedAllowanceAndReconnectErrorsPauseJobs(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	for _, test := range []struct {
		code   string
		status int
		paused bool
	}{{"rate_limit_exceeded", 429, true}, {"invalid_api_key", 409, true}, {"permission_denied", 403, true}, {"unsupported_parameter", 422, false}} {
		t.Run(test.code, func(t *testing.T) {
			f.response = func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":%q}}}\n\n", test.code)
			}
			_, _, err := f.service.GenerateJSON(f.ctx, taskruntime.JSONRequest{TenantID: "owner", Purpose: "extract_note", OperationID: test.code, CallIndex: 1, System: "JSON", User: "Check"})
			var problem *Error
			if !errors.As(err, &problem) || problem.Status != test.status {
				t.Fatalf("stream classification: %v", err)
			}
			var deferred interface{ RetryAt() time.Time }
			if errors.As(err, &deferred) != test.paused {
				t.Fatalf("incorrect job pause: %v", err)
			}
		})
	}
}

func TestUnauthorizedCountingRouteUsesLocalTokensWithoutReconnect(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	f.countStatus.Store(401)
	mux := http.NewServeMux()
	f.service.Register(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("POST", "/api/v1/ai/connection/check", strings.NewReader("{}")).WithContext(f.ctx))
	if response.Code != 200 {
		t.Fatalf("optional counting route blocked a valid connection: %d %s", response.Code, response.Body.String())
	}
	var verified int64
	if err := f.service.DB.Reader().QueryRow(`SELECT verified_at FROM ai_connections WHERE user_id='owner'`).Scan(&verified); err != nil || verified <= 0 {
		t.Fatalf("connection not verified: %v", err)
	}
	if f.generations.Load() != 1 || f.tokens.Load() != 0 {
		t.Fatal("connection check did not use the existing valid token")
	}
	result, err := f.service.Preflight(f.ctx, "SSH", "SSH protects remote access.")
	if err != nil || !result.Allowed || !strings.HasPrefix(result.Method, "local:") {
		t.Fatalf("local count not reported: %+v %v", result, err)
	}
}
func TestResponsesUnauthorizedStillRequiresReconnectAfterCountingFallback(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	f.countStatus.Store(401)
	f.response = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"code":"invalid_api_key"}}`)
	}
	err := f.service.SaveSetting(f.ctx, "study", Setting{DefaultModel, "low"})
	var problem *Error
	if !errors.As(err, &problem) || problem.Code != "chatgpt_reconnect_required" {
		t.Fatalf("genuine inference authentication failure was hidden: %v", err)
	}
}

func TestJSONFormatDoesNotDependOnNoteMentioningJSON(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	f.response = func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []Message `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		mentionsJSON := false
		for _, message := range body.Input {
			if strings.Contains(strings.ToLower(message.Content), "json") {
				mentionsJSON = true
			}
		}
		// Reproduce the route's validation of input separately from instructions.
		if !mentionsJSON {
			fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"type\":\"invalid_request_error\"}}}\n\n")
			return
		}
		if len(body.Input) != 2 || body.Input[0].Role != "developer" || body.Input[1].Role != "user" || body.Input[1].Content != "SSH protects remote access." {
			t.Errorf("format instruction changed the source: %+v", body.Input)
		}
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"model\":\"gpt-6.1-sol\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"ok\\\":\\\"yes\\\"}\"}]}]}}\n\n")
	}
	messages := []Message{{Role: "user", Content: "SSH protects remote access."}}
	out, _, err := f.service.complete(f.ctx, "owner", Setting{DefaultModel, "low"}, "Return JSON.", messages, "ssh-json-regression", true, nil)
	if err != nil || out.Text != `{"ok":"yes"}` {
		t.Fatalf("plain SSH note rejected: %+v %v", out, err)
	}
	if len(messages) != 1 || messages[0].Content != "SSH protects remote access." {
		t.Fatal("caller history mutated")
	}
}

func TestPreflightIncludesJSONMessageAndChatKeepsItsHistory(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	f.countStatus.Store(401)
	const title, content = "SSH", "SSH protects remote access."
	preflight, err := f.service.Preflight(f.ctx, title, content)
	if err != nil {
		t.Fatal(err)
	}
	instructions, source := extract.Prompt(title, content, nil)
	f.response = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"ok\\\":\\\"yes\\\"}\"}]}]}}\n\n")
	}
	_, measured, err := f.service.complete(f.ctx, "owner", Setting{DefaultModel, "low"}, instructions, []Message{{Role: "user", Content: source}}, "", true, nil)
	if err != nil || measured.RequestTokens != preflight.RequestTokens {
		t.Fatalf("admission differs from actual JSON input: preflight=%+v actual=%+v error=%v", preflight, measured, err)
	}
	f.response = func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []Message `json:"input"`
			Text  any       `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if len(body.Input) != 1 || body.Input[0].Content != content || body.Text != nil {
			t.Errorf("chat changed by JSON-mode fix: %+v", body)
		}
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"An explanation.\"}]}]}}\n\n")
	}
	if _, _, err = f.service.complete(f.ctx, "owner", Setting{DefaultModel, "low"}, "Explain.", []Message{{Role: "user", Content: content}}, "", false, nil); err != nil {
		t.Fatal(err)
	}
}

func TestBackgroundGenerationCanOutlastInteractiveClientTimeout(t *testing.T) {
	f := fixture(t)
	f.connect(t)
	f.service.HTTP.Timeout = 100 * time.Millisecond
	f.response = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(250 * time.Millisecond)
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"ok\\\":\\\"yes\\\"}\"}]}]}}\n\n")
	}
	out, _, err := f.service.complete(f.ctx, "owner", Setting{DefaultModel, "low"}, "Return JSON.", []Message{{Role: "user", Content: "SSH protects remote access."}}, "long-background-batch", true, nil)
	if err != nil || out.Text != `{"ok":"yes"}` {
		t.Fatalf("background result cut off: %+v %v", out, err)
	}
	if f.service.HTTP.Timeout != 100*time.Millisecond {
		t.Fatal("shared client's interactive timeout was changed")
	}
}
