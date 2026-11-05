package quota

import (
	"context"
	"errors"
	"testing"
	"time"

	provider "github.com/aleemkin/reka-contracts/invocation"
)

func TestLedgerProjectAndModelIsolation(t *testing.T) {
	ctx := context.Background()
	l := openLedger(t, testDSN(t), Limits{RPM: 1, RPD: 1})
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
	_, err := l.Reserve(ctx, "d", "one", req, 1, now.Add(time.Minute))
	var quota *QuotaError
	if !errors.As(err, &quota) || !quota.RetryAt().After(now) {
		t.Fatalf("expected durable day quota: %v", err)
	}
}

func TestSettlementReconcilesOnlyMatchingQuotaWindows(t *testing.T) {
	ctx := context.Background()
	ledger := openLedger(t, testDSN(t), Limits{RPM: 60000, TPM: 100, TPD: 1000})
	started := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "ten-bytes!", MaxTokens: 20}
	if _, err := ledger.Reserve(ctx, "first", "project", req, 0, started); err != nil {
		t.Fatal(err)
	}
	usage := &provider.GenerateResponse{UsageKnown: true, PromptTokens: 2, CandidateTokens: 3, ThinkingTokens: 4, TotalTokens: 9}
	if err := ledger.Settle(ctx, "first", "success", usage); err != nil {
		t.Fatal(err)
	}
	var minute, day int
	if err := ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil {
		t.Fatal(err)
	}
	if minute != 2 || day != 9 {
		t.Fatalf("actual usage wasn't reconciled: minute=%d day=%d", minute, day)
	}
	if err := ledger.Settle(ctx, "first", "success", usage); err != nil {
		t.Fatal(err)
	}
	if err := ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil || minute != 2 || day != 9 {
		t.Fatalf("duplicate settlement adjusted twice: %d %d %v", minute, day, err)
	}
	if _, err := ledger.Reserve(ctx, "old-window", "project", req, 0, started.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Reserve(ctx, "new-window", "project", req, 0, started.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle(ctx, "old-window", "success", usage); err != nil {
		t.Fatal(err)
	}
	if err := ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil {
		t.Fatal(err)
	}
	if minute != 10 || day != 30 {
		t.Fatalf("old settlement corrupted new window: minute=%d day=%d", minute, day)
	}
	if err := ledger.Settle(ctx, "new-window", "failed", nil); err != nil {
		t.Fatal(err)
	}
	if err := ledger.db.QueryRow("SELECT minute_tokens,day_tokens FROM llm_project_quota").Scan(&minute, &day); err != nil || minute != 10 || day != 30 {
		t.Fatalf("failed reservation was refunded: %d %d %v", minute, day, err)
	}
}

func TestLedgerRejectsFutureSchema(t *testing.T) {
	ctx := context.Background()
	path := testDSN(t)
	ledger := openLedger(t, path, Limits{RPM: 1})
	if _, err := ledger.db.Exec("INSERT INTO llm_sidecar_schema_migrations(version) VALUES(99)"); err != nil {
		t.Fatal(err)
	}
	ledger.Close()
	if other, err := OpenLedger(ctx, path, Limits{RPM: 1}); err == nil {
		other.Close()
		t.Fatal("future schema accepted")
	}
}

func TestIndependentProjectCooldownAndConfiguredLimits(t *testing.T) {
	ctx := context.Background()
	l := openLedger(t, testDSN(t), Limits{RPM: 60000, ProjectModels: map[string]map[string]ModelLimits{"one": {"model": {RPM: 60000, RPD: 1}}, "two": {"model": {RPM: 60000, RPD: 2}}}})
	now := time.Now()
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, Prompt: "text", MaxTokens: 20}
	for _, project := range []string{"one", "two"} {
		if _, err := l.Reserve(ctx, project+"-first", project, req, 0, now); err != nil {
			t.Fatal(err)
		}
	}
	until := now.Add(24 * time.Hour)
	if err := l.Cooldown(ctx, "one", "model", until); err != nil {
		t.Fatal(err)
	}
	if wait, err := l.Reserve(ctx, "one-next", "one", req, 1, now.Add(time.Second)); err != nil || wait < 23*time.Hour {
		t.Fatalf("cooldown not scoped: %v %v", wait, err)
	}
	if wait, err := l.Reserve(ctx, "two-next", "two", req, 1, now.Add(time.Second)); err != nil || wait != 0 {
		t.Fatalf("other project blocked: %v %v", wait, err)
	}
	var exhausted *QuotaError
	if _, err := l.Reserve(ctx, "two-third", "two", req, 2, now.Add(2*time.Second)); !errors.As(err, &exhausted) {
		t.Fatalf("project-specific daily limit lost: %v", err)
	}
}
