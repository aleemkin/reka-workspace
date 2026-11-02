package quota

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	provider "github.com/aleemkin/reka-contracts/invocation"
)

func TestPostgresIndependentReplicas(t *testing.T) {
	ctx := context.Background()
	var err error
	dsn := testDSN(t)
	var ledgers [2]*Ledger
	var wg sync.WaitGroup
	for i := range ledgers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			l, err := OpenLedger(ctx, dsn, Limits{RPM: 1})
			if err != nil {
				t.Error(err)
				return
			}
			ledgers[i] = l
		}(i)
	}
	wg.Wait()
	for _, l := range ledgers {
		if l == nil {
			t.FailNow()
		}
		defer l.Close()
	}
	now := time.Now()
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "balanced", TenantID: "owner", OperationID: "op", JobID: "job"}, MaxTokens: 20}
	var admitted atomic.Int64
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			wait, err := ledgers[i%2].Reserve(ctx, fmt.Sprintf("call-%d", i), "shared-project", req, 0, now)
			if err != nil {
				t.Error(err)
				return
			}
			if wait == 0 {
				admitted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if admitted.Load() != 1 {
		t.Fatalf("quota admitted %d upstream calls", admitted.Load())
	}
	var invocation, outcome, tenant string
	if err = ledgers[0].db.QueryRowContext(ctx, "SELECT id,outcome,tenant_id FROM llm_upstream_invocations").Scan(&invocation, &outcome, &tenant); err != nil {
		t.Fatal(err)
	}
	if outcome != "unknown" || tenant != "owner" {
		t.Fatalf("initial identity/outcome: %s %s", tenant, outcome)
	}
	// Replaying the same reservation concurrently must leave one ledger entry.
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			wait, err := ledgers[i%2].Reserve(ctx, invocation, "shared-project", req, 0, now)
			if err != nil || wait != 0 {
				t.Errorf("replay %v %v", wait, err)
			}
		}(i)
	}
	wg.Wait()
	usage := &provider.GenerateResponse{ModelName: "actual", PromptTokens: 10, CandidateTokens: 2, CachedTokens: 3, ThinkingTokens: 4, TotalTokens: 16}
	for _, ledger := range ledgers {
		if err = ledger.Settle(ctx, invocation, "success", usage); err != nil {
			t.Fatal(err)
		}
	}
	var model string
	var total int
	if err = ledgers[0].db.QueryRow("SELECT actual_model,total_tokens FROM llm_upstream_invocations WHERE id=$1", invocation).Scan(&model, &total); err != nil || model != "actual" || total != 16 {
		t.Fatalf("usage=%s/%d error=%v", model, total, err)
	}
	if err = ledgers[0].Settle(ctx, invocation, "failed", nil); err == nil {
		t.Fatal("settlement conflict accepted")
	}
	var count int
	if err = ledgers[0].db.QueryRowContext(ctx, "SELECT count(*) FROM llm_upstream_invocations").Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d error=%v", count, err)
	}
}
