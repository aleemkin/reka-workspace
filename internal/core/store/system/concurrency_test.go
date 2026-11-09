package system_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

func TestIndependentWorkersClaimAndFenceLeases(t *testing.T) {
	database := testdb.Open(t)
	peer := testdb.Peer(t, database)
	repositories := []*system.JobRepo{system.NewJobRepo(database), system.NewJobRepo(peer)}
	ctx := context.Background()
	now := time.Now()
	const count = 32
	for index := range count {
		if err := repositories[0].Enqueue(ctx, &system.Job{ID: fmt.Sprintf("j%03d", index), Kind: "test", Priority: 1, Payload: []byte(`{}`), Status: "queued", MaxAttempts: 3, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}); err != nil {
			t.Fatal(err)
		}
	}
	var mutex sync.Mutex
	seen := map[string]*system.Job{}
	errs := make(chan error, count+8)
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repo := repositories[worker%2]
			for {
				job, err := repo.Claim(ctx, system.ClaimOptions{WorkerID: fmt.Sprintf("w%d", worker), Now: now, Lease: time.Second, Priority: 1})
				if err != nil {
					errs <- err
					return
				}
				if job == nil {
					return
				}
				mutex.Lock()
				if seen[job.ID] != nil {
					errs <- fmt.Errorf("job %s claimed twice", job.ID)
				}
				seen[job.ID] = job
				mutex.Unlock()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(seen) != count {
		t.Fatalf("claimed %d/%d jobs", len(seen), count)
	}
	old := seen["j000"]
	after := now.Add(2 * time.Second)
	if _, err := repositories[1].ReclaimExpiredLeases(ctx, after.UnixMilli(), after.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	fresh, err := repositories[1].Claim(ctx, system.ClaimOptions{WorkerID: "replacement", Now: after, Lease: time.Second, Priority: 1})
	if err != nil || fresh == nil {
		t.Fatalf("reclaim: %+v %v", fresh, err)
	}
	if fresh.ID != old.ID || fresh.ClaimToken == old.ClaimToken {
		t.Fatalf("fresh claim did not rotate token: %+v", fresh)
	}
	if err = repositories[0].Complete(ctx, old.ID, old.ClaimToken, after.UnixMilli()); !errors.Is(err, system.ErrLeaseLost) {
		t.Fatalf("old completion accepted: %v", err)
	}
	if err = repositories[0].ExtendLease(ctx, old.ID, old.ClaimToken, after.Add(time.Hour).UnixMilli(), after.UnixMilli()); !errors.Is(err, system.ErrLeaseLost) {
		t.Fatalf("old heartbeat accepted: %v", err)
	}
	if err = repositories[1].Complete(ctx, fresh.ID, fresh.ClaimToken, after.UnixMilli()); err != nil {
		t.Fatal(err)
	}
}
