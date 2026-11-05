package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-inference/internal/provider"
)

func TestConfiguredRoutingActualModelAndAttribution(t *testing.T) {
	ctx := context.Background()
	calls := 0
	ledger := openTestLedger(t, testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeOff})
	p := testProvider(t, ledger, Config{Model: "balanced", AllowedModels: []string{"flagship"}}, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if !strings.Contains(r.URL.Path, "models/flagship:generateContent") {
			t.Errorf("requested path %s", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if generation, ok := body["generationConfig"].(map[string]any); !ok || generation["temperature"] != float64(0) {
			t.Errorf("deterministic zero temperature was dropped: %v", body["generationConfig"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"```json\\n{\\\"ok\\\":true}\\n```\"}]}}],\"modelVersion\":\"flagship-actual\",\"usageMetadata\":{\"promptTokenCount\":10,\"candidatesTokenCount\":2,\"cachedContentTokenCount\":3,\"thoughtsTokenCount\":4,\"totalTokenCount\":16}}"))
	})
	if _, err := ledger.db.Exec("CREATE TABLE jobs(id TEXT PRIMARY KEY,claim_token TEXT,status TEXT,lease_until BIGINT,tenant_id TEXT,tariff_version TEXT,model TEXT,billing_exempt INTEGER DEFAULT 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.db.Exec("INSERT INTO jobs VALUES('job','claim','running',$1,'tenant','','flagship',1)", time.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "flagship", TenantID: "tenant", OperationID: "operation", JobID: "job", ClaimToken: "claim", Purpose: "judge"}, Prompt: "test", MaxTokens: 20}
	resp, err := p.GenerateContent(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != `{"ok":true}` || resp.ModelName != "flagship-actual" || resp.FinishReason != "STOP" || resp.CachedTokens != 3 || resp.ThinkingTokens != 4 || resp.TotalTokens != 16 {
		t.Fatalf("response %+v", resp)
	}
	var owner, operation, job, outcome string
	if err := ledger.db.QueryRow("SELECT tenant_id,operation_id,job_id,outcome FROM llm_upstream_invocations WHERE id=$1", resp.InvocationID).Scan(&owner, &operation, &job, &outcome); err != nil {
		t.Fatal(err)
	}
	if owner != "tenant" || operation != "operation" || job != "job" || outcome != "success" {
		t.Fatalf("ledger identity %q %q %q %q", owner, operation, job, outcome)
	}
	req.Model = "arbitrary"
	if _, err = p.GenerateContent(ctx, req); err == nil {
		t.Fatal("accepted unconfigured model")
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestCloseReleasesQuotaWait(t *testing.T) {
	ctx := context.Background()
	ledger := openTestLedger(t, testDSN(t), Limits{RPM: 1}, commerce.Config{Mode: commerce.ModeOff})
	p := testProvider(t, ledger, Config{APIKeys: []string{"test", "test-two"}, ProjectRPM: 1}, nil)
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "tenant"}}
	if _, err := ledger.Reserve(ctx, "first", "project", req, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { _, err := p.GenerateContent(ctx, req); finished <- err }()
	// Closing remains safe after a durable quota deferral.
	time.Sleep(20 * time.Millisecond)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("expected shutdown error")
		}
	case <-time.After(time.Second):
		t.Fatal("close did not release quota waiter")
	}
	if err := p.Close(); err != nil {
		t.Fatal("close must be idempotent", err)
	}
}

func TestLongCooldownDefersWithoutUpstreamOrRetryBudget(t *testing.T) {
	ctx := context.Background()
	ledger := openTestLedger(t, testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeOff})
	calls := 0
	p := testProvider(t, ledger, Config{}, func(w http.ResponseWriter, r *http.Request) { calls++ })
	until := time.Now().Add(24 * time.Hour)
	if err := ledger.Cooldown(ctx, "project", "model", until); err != nil {
		t.Fatal(err)
	}
	// Cooldown updates an existing quota row.
	if _, err := ledger.db.Exec("INSERT INTO llm_project_quota(project,model,next_at) VALUES('project','model',$1) ON CONFLICT(project,model) DO UPDATE SET next_at=excluded.next_at", until.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_, err := p.GenerateContent(ctx, provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "test", MaxTokens: 20})
	var quota *QuotaError
	if !errors.As(err, &quota) || quota.RetryAt().Before(until.Add(-time.Second)) {
		t.Fatalf("lost cooldown: %v", err)
	}
	if calls != 0 || time.Since(started) > time.Second {
		t.Fatal("cooldown held RPC open or called upstream")
	}
}

func TestProjectRouterUsesIndependentQuotaThroughCommerce(t *testing.T) {
	ctx := context.Background()
	ledger := openTestLedger(t, testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeOff})
	calls := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{}"}]}}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}`))
	}
	first := testProvider(t, ledger, Config{}, handler)
	second := testProvider(t, ledger, Config{}, handler)
	second.project = "other"
	if _, err := ledger.db.Exec("INSERT INTO llm_project_quota(project,model,next_at) VALUES('project','model',$1)", time.Now().Add(24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	router := &ProjectRouter{providers: []provider.Provider{first, second}}
	if _, err := router.GenerateContent(ctx, provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "test", MaxTokens: 20}); err != nil {
		t.Fatal(err)
	}
	var project string
	if err := ledger.db.QueryRow("SELECT project FROM llm_upstream_invocations").Scan(&project); err != nil || project != "other" || calls != 1 {
		t.Fatalf("wrong upstream quota bucket: %s calls=%d error=%v", project, calls, err)
	}
}

func TestProvider429CooldownIsSharedAcrossKeysAndReplicas(t *testing.T) {
	ctx := context.Background()
	calls := 0
	path := testDSN(t)
	ledger := openTestLedger(t, path, Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeOff})
	p := testProvider(t, ledger, Config{APIKeys: []string{"one", "two"}}, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"quota exhausted","details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"120s"}]}}`))
	})
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "test", MaxTokens: 20}
	started := time.Now()
	_, err := p.GenerateContent(ctx, req)
	var quota *QuotaError
	if !errors.As(err, &quota) || quota.RetryAt().Before(started.Add(119*time.Second)) {
		t.Fatalf("RetryInfo lost: %v", err)
	}
	if calls != 1 {
		t.Fatalf("provider429 retried through %d keys instead of sharing cooldown", calls)
	}
	replica := openTestLedger(t, path, Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeOff})
	defer replica.Close()
	wait, err := replica.Reserve(ctx, "other-call", "project", req, 0, time.Now())
	if err != nil || wait < 119*time.Second {
		t.Fatalf("shared cooldown missing: %v %v", wait, err)
	}
	var count int
	if err = ledger.db.QueryRow("SELECT count(*) FROM llm_upstream_invocations WHERE outcome='failed'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("HTTP failure accounting: %d %v", count, err)
	}
}

func TestAllKeysCoolingWaitIsCancellationAware(t *testing.T) {
	pool := &clientPool{slots: []*clientSlot{{}, {}}}
	for _, slot := range pool.slots {
		slot.markCooldown(time.Hour)
	}
	if pool.pick() != nil {
		t.Fatal("picked a cooling API key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := pool.wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cooldown wait: %v", err)
	}
}

func TestInterruptedUpstreamRetainsUnknownOutcome(t *testing.T) {
	arrived := make(chan struct{})
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ledger := openTestLedger(t, testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeOff})
	p := testProvider(t, ledger, Config{}, func(w http.ResponseWriter, r *http.Request) { close(arrived); <-release })
	finished := make(chan error, 1)
	go func() {
		_, err := p.GenerateContent(ctx, provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "test", MaxTokens: 20})
		finished <- err
	}()
	select {
	case <-arrived:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("upstream not reached")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cancellation %v", err)
		}
	case <-time.After(time.Second):
		t.Error("upstream did not cancel")
	}
	close(release)
	var outcome string
	if err := ledger.db.QueryRow("SELECT outcome FROM llm_upstream_invocations").Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "unknown" {
		t.Fatalf("interrupted call claimed known outcome: %s", outcome)
	}
}

func TestProviderValidationImmediateCancellationAndClose(t *testing.T) {
	ctx := context.Background()
	l := openTestLedger(t, testDSN(t), Limits{RPM: 1}, commerce.Config{Mode: commerce.ModeOff})
	cfg := Config{APIKeys: []string{"test"}, Project: "project", Model: "model", ProjectRPM: 0, Ledger: l.Ledger}
	if _, err := NewProvider(ctx, cfg); err == nil {
		t.Fatal("invalid rate accepted")
	}
	cfg.ProjectRPM = 1
	p, err := NewProvider(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// The first durable admission is immediately eligible (no ticker warmup).
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}}
	if wait, err := l.Reserve(ctx, "first", "project", req, 0, time.Now()); err != nil || wait != 0 {
		t.Fatalf("initial admission: %v %v", wait, err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = p.GenerateContent(cancelCtx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = p.GenerateContent(ctx, req); err == nil {
		t.Fatal("closed provider accepted request")
	}
}
