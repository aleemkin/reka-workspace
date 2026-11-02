package quota

import (
	"context"
	"errors"

	"sync"
	"testing"
	"time"

	provider "github.com/aleemkin/reka-contracts/invocation"
)

func TestLedgerIndependentReplicasQuotaAndSettlement(t *testing.T) {
	ctx := context.Background()
	path := testDSN(t)
	a, err := OpenLedger(ctx, path, Limits{RPM: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := OpenLedger(ctx, path, Limits{RPM: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	now := time.Now()
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", OperationID: "op", JobID: "job"}, Prompt: "text", MaxTokens: 20}
	var wg sync.WaitGroup
	var mu sync.Mutex
	admitted := 0
	for i, l := range []*Ledger{a, b} {
		wg.Add(1)
		go func(l *Ledger, id string) {
			defer wg.Done()
			wait, err := l.Reserve(ctx, id, "project", req, 0, now)
			if err != nil {
				t.Error(err)
				return
			}
			if wait == 0 {
				mu.Lock()
				admitted++
				mu.Unlock()
			}
		}(l, string(rune('a'+i)))
	}
	wg.Wait()
	if admitted != 1 {
		t.Fatalf("admitted %d; project/model capacity must be shared", admitted)
	}
	var id, outcome, tenant string
	if err = a.db.QueryRow("SELECT id,outcome,tenant_id FROM llm_upstream_invocations").Scan(&id, &outcome, &tenant); err != nil {
		t.Fatal(err)
	}
	if outcome != "unknown" || tenant != "owner" {
		t.Fatalf("initial identity/outcome: %s %s", tenant, outcome)
	}
	if wait, err := b.Reserve(ctx, id, "project", req, 0, now); err != nil || wait != 0 {
		t.Fatalf("idempotent reserve: %v %v", wait, err)
	}
	resp := &provider.GenerateResponse{ModelName: "actual", PromptTokens: 10, CandidateTokens: 2, CachedTokens: 3, ThinkingTokens: 4, TotalTokens: 16}
	for i := 0; i < 2; i++ {
		if err = b.Settle(ctx, id, "success", resp); err != nil {
			t.Fatal(err)
		}
	}
	var model string
	var total int
	if err = a.db.QueryRow("SELECT actual_model,total_tokens FROM llm_upstream_invocations WHERE id=$1", id).Scan(&model, &total); err != nil {
		t.Fatal(err)
	}
	if model != "actual" || total != 16 {
		t.Fatalf("usage %q %d", model, total)
	}
	if err = a.Settle(ctx, id, "failed", nil); err == nil {
		t.Fatal("expected settlement conflict")
	}
}

func TestLedgerProjectAndModelIsolation(t *testing.T) {
	ctx := context.Background()
	l, err := OpenLedger(ctx, testDSN(t), Limits{RPM: 1, RPD: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "first"}}
	now := time.Now()
	for i, project := range []string{"one", "two"} {
		if wait, err := l.Reserve(ctx, string(rune('a'+i)), project, req, 0, now); err != nil || wait != 0 {
			t.Fatalf("reserve: %s %v %v", project, wait, err)
		}
	}
	req.Model = "second"
	if wait, err := l.Reserve(ctx, "c", "one", req, 0, now); err != nil || wait != 0 {
		t.Fatalf("model isolation: %v %v", wait, err)
	}
	_, err = l.Reserve(ctx, "d", "one", req, 1, now.Add(time.Minute))
	var quota *QuotaError
	if !errors.As(err, &quota) || !quota.RetryAt().After(now) {
		t.Fatalf("expected durable day quota: %v", err)
	}
}

func TestSettlementReconcilesOnlyMatchingQuotaWindows(t *testing.T) {
	ctx := context.Background()
	ledger, err := OpenLedger(ctx, testDSN(t), Limits{RPM: 60000, TPM: 100, TPD: 1000})
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	started := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "ten-bytes!", MaxTokens: 20}
	if _, err = ledger.Reserve(ctx, "first", "project", req, 0, started); err != nil {
		t.Fatal(err)
	}
	usage := &provider.GenerateResponse{UsageKnown: true, PromptTokens: 2, CandidateTokens: 3, ThinkingTokens: 4, TotalTokens: 9}
	if err = ledger.Settle(ctx, "first", "success", usage); err != nil {
		t.Fatal(err)
	}
	var minute, day int
	if err = ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil {
		t.Fatal(err)
	}
	if minute != 2 || day != 9 {
		t.Fatalf("actual usage wasn't reconciled: minute=%d day=%d", minute, day)
	}
	if err = ledger.Settle(ctx, "first", "success", usage); err != nil {
		t.Fatal(err)
	}
	if err = ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil || minute != 2 || day != 9 {
		t.Fatalf("duplicate settlement adjusted twice: %d %d %v", minute, day, err)
	}
	if _, err = ledger.Reserve(ctx, "old-window", "project", req, 0, started.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err = ledger.Reserve(ctx, "new-window", "project", req, 0, started.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if err = ledger.Settle(ctx, "old-window", "success", usage); err != nil {
		t.Fatal(err)
	}
	if err = ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil {
		t.Fatal(err)
	}
	if minute != 10 || day != 30 {
		t.Fatalf("old settlement corrupted new window: minute=%d day=%d", minute, day)
	}
	if err = ledger.Settle(ctx, "new-window", "failed", nil); err != nil {
		t.Fatal(err)
	}
	if err = ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil || minute != 10 || day != 30 {
		t.Fatalf("failed reservation was refunded: %d %d %v", minute, day, err)
	}
}

func TestLedgerRejectsFutureSchema(t *testing.T) {
	ctx := context.Background()
	path := testDSN(t)
	ledger, err := OpenLedger(ctx, path, Limits{RPM: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ledger.db.Exec("INSERT INTO llm_sidecar_schema_migrations(version) VALUES(99)"); err != nil {
		t.Fatal(err)
	}
	ledger.Close()
	if other, err := OpenLedger(ctx, path, Limits{RPM: 1}); err == nil {
		other.Close()
		t.Fatal("future schema accepted")
	}
}
