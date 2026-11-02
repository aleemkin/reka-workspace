package gemini

import (
	"bytes"
	"context"
	commerce "github.com/aleemkin/reka-commerce"

	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"

	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-inference/internal/provider/resilience"
	"google.golang.org/genai"
)

func commercialLedger(t *testing.T) *testLedger {
	t.Helper()
	l, err := openTestLedger(t, context.Background(), testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeEnforced, RequireRecoveryGate: true, Models: []string{"model"}, CheckpointKey: bytes.Repeat([]byte{5}, 32), Rates: []commerce.RateCard{{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 500}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = l.commerce.SetRecoveryGate(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	return l
}
func commercialProvider(t *testing.T, l *testLedger, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	p, err := NewProvider(context.Background(), Config{APIKeys: []string{"test"}, Project: "project", Model: "model", RPMPerKey: 60000, Ledger: l.Ledger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{APIKey: "test", Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{BaseURL: server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	p.pool.slots[0].client = client
	return p
}
func TestCommercialAdmissionAtomicWithQuotaAndCheckpointReplay(t *testing.T) {
	ctx := context.Background()
	l := commercialLedger(t)
	var counts, generations atomic.Int64
	p := commercialProvider(t, l, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, ":countTokens") {
			counts.Add(1)
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			generation, ok := req["generateContentRequest"].(map[string]any)
			if !ok {
				t.Error("counting omitted exact generation envelope")
			}
			if _, ok := generation["systemInstruction"]; !ok {
				t.Error("counting omitted system instructions")
			}
			if generation["model"] != "models/model" || generation["generationConfig"] == nil || req["contents"] != nil {
				t.Error("counting differs from dispatched generation")
			}
			w.Write([]byte(`{"totalTokens":20}`))
			return
		}
		generations.Add(1)
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"invalid structured JSON"}]}}],"modelVersion":"model-actual","usageMetadata":{"promptTokenCount":20,"cachedContentTokenCount":5,"candidatesTokenCount":10,"thoughtsTokenCount":3,"totalTokenCount":33}}`))
	})
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: "logical", TariffVersion: "v1"}, Prompt: "request", SystemInstruction: "strict JSON", MaxTokens: 15}
	if _, err := p.GenerateContent(ctx, req); !errors.Is(err, commerce.ErrBillingRequired) {
		t.Fatalf("unfunded: %v", err)
	}
	var reserved int
	if err := l.db.QueryRow("SELECT COUNT(*) FROM llm_upstream_invocations").Scan(&reserved); err != nil || reserved != 0 {
		t.Fatal("unfunded call consumed quota", reserved, err)
	}
	if generations.Load() != 0 {
		t.Fatal("unfunded generation dispatched")
	}
	if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	resp, err := p.GenerateContent(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	// Reuse remains available during provider outages and key cooldown.
	p.circuit = resilience.NewCircuitBreaker(1, time.Hour)
	permit, _ := p.circuit.Allow()
	permit.Failure()
	p.pool.slots[0].markCooldown(time.Hour)
	again, err := p.GenerateContent(ctx, req)
	if err != nil || again.InvocationID != resp.InvocationID {
		t.Fatal(again, err)
	}
	if generations.Load() != 1 || counts.Load() != 2 {
		t.Fatal("checkpoint replay invoked upstream", generations.Load(), counts.Load())
	}
	b, err := l.commerce.Balance(ctx, "owner")
	if err != nil || b.BalanceUnits != 100000-8125 || b.ReservedUnits != 0 {
		t.Fatal(b, err)
	}
	req.Prompt = "changed"
	if _, err = p.GenerateContent(ctx, req); !errors.Is(err, commerce.ErrConflict) {
		t.Fatal("call fingerprint conflict accepted", err)
	}
	var known int
	var tariff, disposition string
	if err = l.db.QueryRow("SELECT usage_known,tariff_version,billing_disposition FROM llm_upstream_invocations").Scan(&known, &tariff, &disposition); err != nil || known != 1 || tariff != "v1" || disposition != "charged" {
		t.Fatal(known, tariff, disposition, err)
	}
	if err = l.commerce.CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
func TestCommercialInterruptedCallNeverSilentlyRepeats(t *testing.T) {
	l := commercialLedger(t)
	ctx := context.Background()
	if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	arrived := make(chan struct{})
	release := make(chan struct{})
	var generations atomic.Int64
	p := commercialProvider(t, l, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ":countTokens") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"totalTokens":20}`))
			return
		}
		generations.Add(1)
		close(arrived)
		<-release
	})
	callCtx, cancel := context.WithCancel(ctx)
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: "lost", TariffVersion: "v1"}, Prompt: "input", MaxTokens: 15}
	done := make(chan error, 1)
	go func() { _, err := p.GenerateContent(callCtx, req); done <- err }()
	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("request never arrived")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	if _, err := p.GenerateContent(ctx, req); !errors.Is(err, commerce.ErrUnknownCall) {
		t.Fatal(err)
	}
	if generations.Load() != 1 {
		t.Fatal("uncertain call repeated")
	}
	b, _ := l.commerce.Balance(ctx, "owner")
	if b.ReservedUnits != 9500 {
		t.Fatal(b)
	}
	if err := l.commerce.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b, _ = l.commerce.Balance(ctx, "owner")
	if b.ReservedUnits != 0 || b.BalanceUnits != 100000 {
		t.Fatal(b)
	}
}

func TestCommercialLateMeasuredEvidenceIsPlatformExpense(t *testing.T) {
	ctx := context.Background()
	l := commercialLedger(t)
	if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: "late", TariffVersion: "v1"}, ExactInputKnown: true, ExactInputTokens: 20, InputFingerprint: "digest", MaxTokens: 15}
	if _, err := l.Reserve(ctx, "invocation", "project", req, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := l.Settle(ctx, "invocation", "success", &provider.GenerateResponse{Content: "private response"}); err != nil {
		t.Fatal(err)
	}
	if err := l.commerce.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	u := &provider.GenerateResponse{UsageKnown: true, ModelName: "actual-model", PromptTokens: 20, CachedTokens: 5, CandidateTokens: 10, ThinkingTokens: 3, TotalTokens: 33, Content: "private response"}
	for range 2 {
		if err := l.Settle(ctx, "invocation", "success", u); err != nil {
			t.Fatal(err)
		}
	}
	b, err := l.commerce.Balance(ctx, "owner")
	if err != nil || b.ReservedUnits != 0 || b.BalanceUnits != 100000 {
		t.Fatal(b, err)
	}
	var disposition string
	var known, dayTokens int
	if err = l.db.QueryRow("SELECT billing_disposition,usage_known FROM llm_upstream_invocations").Scan(&disposition, &known); err != nil || disposition != "platform_expense" || known != 1 {
		t.Fatal(disposition, known, err)
	}
	if err = l.db.QueryRow("SELECT day_tokens FROM llm_project_quota").Scan(&dayTokens); err != nil || dayTokens != 33 {
		t.Fatal(dayTokens, err)
	}
	u.TotalTokens++
	if err = l.Settle(ctx, "invocation", "success", u); !errors.Is(err, commerce.ErrConflict) {
		t.Fatal(err)
	}
}

func TestCommercialInvalidMetadataIsDurableAndNeverChargedOrRedispatched(t *testing.T) {
	for _, kind := range []string{"negative", "cache", "total"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			l := commercialLedger(t)
			if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
				t.Fatal(err)
			}
			metadata := map[string]int{"promptTokenCount": 20, "cachedContentTokenCount": 5, "candidatesTokenCount": 10, "thoughtsTokenCount": 3, "totalTokenCount": 33}
			switch kind {
			case "negative":
				metadata["promptTokenCount"] = -1
			case "cache":
				metadata["cachedContentTokenCount"] = 21
			case "total":
				metadata["totalTokenCount"] = 34
			}
			var generations atomic.Int64
			p := commercialProvider(t, l, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, ":countTokens") {
					w.Write([]byte(`{"totalTokens":20}`))
					return
				}
				generations.Add(1)
				json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": `{"ok":true}`}}}}}, "modelVersion": "model-actual", "usageMetadata": metadata})
			})
			req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: kind, TariffVersion: "v1"}, Prompt: "request", MaxTokens: 15}
			for range 2 {
				result, err := p.GenerateContent(ctx, req)
				if err != nil || result.Content != `{"ok":true}` {
					t.Fatal(result, err)
				}
			}
			if generations.Load() != 1 {
				t.Fatal("invalid metadata caused repeat generation", generations.Load())
			}
			var input, cached, total, known int
			var disposition string
			if err := l.db.QueryRow("SELECT input_tokens,cached_tokens,total_tokens,usage_known,billing_disposition FROM llm_upstream_invocations").Scan(&input, &cached, &total, &known, &disposition); err != nil || input != metadata["promptTokenCount"] || cached != metadata["cachedContentTokenCount"] || total != metadata["totalTokenCount"] || known != 1 || disposition != "invalid_usage" {
				t.Fatal(input, cached, total, known, disposition, err)
			}
			b, _ := l.commerce.Balance(ctx, "owner")
			if b.BalanceUnits != 100000 || b.ReservedUnits != 9500 {
				t.Fatal(b)
			}
			if err := l.commerce.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
				t.Fatal(err)
			}
			b, _ = l.commerce.Balance(ctx, "owner")
			if b.BalanceUnits != 100000 || b.ReservedUnits != 0 {
				t.Fatal(b)
			}
			if err := l.commerce.CheckInvariants(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCommercialQuotaDeferralsDoNotExhaustPersistentCallSequence(t *testing.T) {
	ctx := context.Background()
	l := commercialLedger(t)
	if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	var generations atomic.Int64
	p := commercialProvider(t, l, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, ":countTokens") {
			w.Write([]byte(`{"totalTokens":20}`))
			return
		}
		if generations.Add(1) <= 6 {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"quota exhausted"}}`))
			return
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{}"}]}}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":10,"totalTokenCount":30}}`))
	})
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: "deferrals", TariffVersion: "v1"}, Prompt: "request", MaxTokens: 15}
	for range 6 {
		_, err := p.GenerateContent(ctx, req)
		var quota *QuotaError
		if !errors.As(err, &quota) {
			t.Fatal(err)
		}
		if _, err = l.db.Exec("UPDATE llm_project_quota SET next_at=0"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.GenerateContent(ctx, req); err != nil {
		t.Fatal("known quota failures exhausted resumed call", err)
	}
	if _, err := p.GenerateContent(ctx, req); err != nil || generations.Load() != 7 {
		t.Fatal("completed call repeated", generations.Load(), err)
	}
	b, _ := l.commerce.Balance(ctx, "owner")
	if b.BalanceUnits != 93000 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
}
