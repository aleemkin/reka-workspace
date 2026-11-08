package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/store/system"
)

func TestProviderDeferralPreservesLastRetryAndClaimFence(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	now := time.Now()
	job := &system.Job{ID: "provider-outage", Kind: "extract_note", Priority: 1, Status: "queued", Attempts: 7, MaxAttempts: 8, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}
	if err := f.repo.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := f.repo.Claim(ctx, system.ClaimOptions{WorkerID: "worker", Now: now, Lease: time.Minute, Priority: 1})
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v", err)
	}
	retryAt := now.Add(30 * time.Second)
	f.runner.failJob(ctx, claimed, &commerce.RetryError{At: retryAt})
	var state string
	var attempts int
	var after int64
	if err := f.repo.Reader().QueryRowContext(ctx, "SELECT status,attempts,run_after FROM jobs WHERE id=$1", job.ID).Scan(&state, &attempts, &after); err != nil {
		t.Fatal(err)
	}
	if state != "queued" || attempts != 7 || after != retryAt.UnixMilli() {
		t.Fatalf("lost durable retry: %s attempts=%d after=%d", state, attempts, after)
	}
	if err := f.repo.Complete(ctx, claimed.ID, claimed.ClaimToken, now.UnixMilli()); err == nil {
		t.Fatal("deferred claim can still commit")
	}
}
