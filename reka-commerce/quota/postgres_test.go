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
	var invocation string
	if err = ledgers[0].db.QueryRowContext(ctx, "SELECT id FROM llm_upstream_invocations").Scan(&invocation); err != nil {
		t.Fatal(err)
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
	for _, l := range ledgers {
		if err = l.Settle(ctx, invocation, "success", &provider.GenerateResponse{ModelName: "balanced-v1", TotalTokens: 4}); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err = ledgers[0].db.QueryRowContext(ctx, "SELECT count(*) FROM llm_upstream_invocations").Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d error=%v", count, err)
	}
}
