package quota

import (
	"context"
	"fmt"

	"testing"
	"time"

	provider "github.com/aleemkin/reka-contracts/invocation"
)

func TestPersistentFairnessRoundRobinWithThreeInteractiveTurns(t *testing.T) {
	ctx := context.Background()
	l, err := OpenLedger(ctx, testDSN(t), Limits{RPM: 60000})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	now := time.Now()
	for _, tenant := range []string{"a", "b", "c", "d"} {
		pool := "interactive"
		if tenant == "d" {
			pool = "background"
		}
		if _, err = l.db.Exec("INSERT INTO llm_quota_waiters(project,model,tenant_id,pool,last_seen) VALUES('project','model',$1,$2,$3)", tenant, pool, now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	for i, tenant := range []string{"a", "b", "c", "d", "a", "b", "c", "d"} {
		pool := "interactive"
		if tenant == "d" {
			pool = "background"
		}
		req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: tenant, Pool: pool}, MaxTokens: 1}
		at := now.Add(time.Duration(i) * time.Millisecond)
		if wait, err := l.Reserve(ctx, fmt.Sprintf("call-%d", i), "project", req, 0, at); err != nil || wait != 0 {
			t.Fatalf("turn %d for %s: wait=%s err=%v", i, tenant, wait, err)
		}
		// Simulate that tenant retaining more work after its single fair turn.
		if _, err = l.db.Exec("INSERT INTO llm_quota_waiters(project,model,tenant_id,pool,last_seen) VALUES('project','model',$1,$2,$3)", tenant, pool, at.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjectModelLimitsRemainSharedAcrossReplicaConfiguration(t *testing.T) {
	ctx := context.Background()
	path := testDSN(t)
	first, err := OpenLedger(ctx, path, Limits{RPM: 60000, Models: map[string]ModelLimits{"model": {RPM: 60000, RPD: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	peer, err := OpenLedger(ctx, path, Limits{RPM: 60000})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner"}, MaxTokens: 1}
	now := time.Now()
	if _, err = first.Reserve(ctx, "first", "project", req, 0, now); err != nil {
		t.Fatal(err)
	}
	if _, err = peer.Reserve(ctx, "second", "project", req, 0, now.Add(time.Second)); err == nil {
		t.Fatal("replica multiplied configured project/model daily capacity")
	}
}
