package system_test

import (
	"context"
	"fmt"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"testing"
	"time"
)

func TestPersistentFairClaimsWeightAndTenantTurns(t *testing.T) {
	database := testdb.Open(t)
	peer := testdb.Peer(t, database)
	repos := []*system.JobRepo{system.NewJobRepo(database), system.NewJobRepo(peer)}
	ctx := context.Background()
	now := time.Now()
	// The noisy tenant has a much older backlog. Each tenant still receives a turn.
	for priority := 0; priority < 2; priority++ {
		for i := 0; i < 20; i++ {
			tenant := "noisy"
			if i%2 == 1 {
				tenant = "quiet"
			}
			j := &system.Job{ID: fmt.Sprintf("p%d-%02d", priority, i), Kind: "fair", TenantID: tenant, Priority: priority, Status: "queued", MaxAttempts: 8, RunAfter: now.Add(-time.Hour + time.Duration(i)*time.Second).UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}
			if e := repos[0].Enqueue(ctx, j); e != nil {
				t.Fatal(e)
			}
		}
	}
	pools := []int{}
	tenants := map[int][]string{}
	for i := 0; i < 8; i++ {
		job, e := repos[i%2].ClaimFair(ctx, system.ClaimOptions{WorkerID: fmt.Sprintf("replica-%d", i%2), Now: now, Lease: time.Minute, Priority: i % 2})
		if e != nil || job == nil {
			t.Fatalf("%+v %v", job, e)
		}
		pools = append(pools, job.Priority)
		tenants[job.Priority] = append(tenants[job.Priority], job.TenantID)
		if e = repos[i%2].Complete(ctx, job.ID, job.ClaimToken, now.UnixMilli()); e != nil {
			t.Fatal(e)
		}
	}
	for i, pool := range pools {
		expected := 0
		if i%4 == 3 {
			expected = 1
		}
		if pool != expected {
			t.Fatalf("weight schedule %v", pools)
		}
	}
	for pool, turns := range tenants {
		for i := 1; i < len(turns); i++ {
			if turns[i] == turns[i-1] {
				t.Fatalf("pool %d tenant starvation %v", pool, turns)
			}
		}
	}
}
func TestFairClaimsRemainWorkConserving(t *testing.T) {
	database := testdb.Open(t)
	repo := system.NewJobRepo(database)
	now := time.Now()
	j := &system.Job{ID: "background-only", Kind: "fair", TenantID: "tenant", Priority: 1, Status: "queued", MaxAttempts: 8, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}
	if e := repo.Enqueue(context.Background(), j); e != nil {
		t.Fatal(e)
	}
	job, e := repo.ClaimFair(context.Background(), system.ClaimOptions{WorkerID: "worker", Now: now, Lease: time.Minute, Priority: 0})
	if e != nil || job == nil || job.Priority != 1 {
		t.Fatalf("idle capacity left unused: %+v %v", job, e)
	}
}
