package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-inference/internal/provider/resilience"
)

func TestCommercialAdmissionAtomicWithQuotaAndCheckpointReplay(t *testing.T) {
	ctx := context.Background()
	l := commercialLedger(t)
	var counts, generations atomic.Int64
	p := testProvider(t, l, Config{}, func(w http.ResponseWriter, r *http.Request) {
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
	p := testProvider(t, l, Config{}, func(w http.ResponseWriter, r *http.Request) {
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

func TestCommercialQuotaDeferralsDoNotExhaustPersistentCallSequence(t *testing.T) {
	ctx := context.Background()
	l := commercialLedger(t)
	if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	var generations atomic.Int64
	p := testProvider(t, l, Config{}, func(w http.ResponseWriter, r *http.Request) {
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
