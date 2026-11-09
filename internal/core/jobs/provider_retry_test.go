package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/store/system"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

// A paid upstream failure uses the job's budget: the last attempt revives the
// job after the next UTC midnight, and once revivals run out the dead hook runs.
func TestPaidFailureRevivesThenReportsDeath(t *testing.T) {
	f := newJobFixture(t)
	ctx := context.Background()
	now := time.Now()
	var died []string
	f.runner.OnDead("extract_note", func(_ context.Context, job system.Job) { died = append(died, job.ID) })
	job := &system.Job{ID: "timeouts", Kind: "extract_note", Priority: 1, Status: "queued", MaxAttempts: 1, MaxRevivals: 1, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}
	if err := f.repo.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	timeout := status.Error(codes.Unavailable, "language model timed out")
	claim := func(at time.Time) *system.Job {
		t.Helper()
		claimed, err := f.repo.Claim(ctx, system.ClaimOptions{WorkerID: "worker", Now: at, Lease: time.Minute, Priority: 1})
		if err != nil || claimed == nil {
			t.Fatalf("claim at %s: %v", at, err)
		}
		return claimed
	}
	f.runner.failJob(ctx, claim(now), commerce.DecodeError(timeout))
	var state string
	var attempts int
	var after int64
	if err := f.repo.Reader().QueryRowContext(ctx, "SELECT status,attempts,run_after FROM jobs WHERE id=$1", job.ID).Scan(&state, &attempts, &after); err != nil {
		t.Fatal(err)
	}
	midnight := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	if state != "queued" || attempts != 0 || after < midnight.UnixMilli() || after > midnight.Add(15*time.Minute).UnixMilli() || len(died) != 0 {
		t.Fatalf("revival: %s attempts=%d after=%s died=%v", state, attempts, time.UnixMilli(after).UTC(), died)
	}
	f.runner.failJob(ctx, claim(time.UnixMilli(after)), commerce.DecodeError(timeout))
	if len(died) != 1 || died[0] != job.ID {
		t.Fatalf("dead hook calls = %v", died)
	}
}
