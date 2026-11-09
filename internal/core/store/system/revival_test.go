package system_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

// An exhausted job is revived once with a fresh budget at the revival time,
// and dies when the revived budget runs out too.
func TestExhaustedJobIsRevivedOnceThenDies(t *testing.T) {
	repo := system.NewJobRepo(testdb.Open(t))
	ctx := context.Background()
	now := time.Now()
	revive := now.Add(12 * time.Hour)
	if err := repo.Enqueue(ctx, &system.Job{ID: "j", Kind: "test", Priority: 1, Payload: []byte(`{}`), Status: "queued", MaxAttempts: 2, MaxRevivals: 1, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	fail := func(at time.Time, want string) {
		t.Helper()
		job, err := repo.Claim(ctx, system.ClaimOptions{WorkerID: "w", Now: at, Lease: time.Minute, Priority: 1})
		if err != nil || job == nil {
			t.Fatalf("claim at %s: %v %v", at, job, err)
		}
		status, err := repo.Fail(ctx, job.ID, job.ClaimToken, "upstream timed out", at.UnixMilli(), revive.UnixMilli(), at.UnixMilli(), false)
		if err != nil || status != want {
			t.Fatalf("fail = %q, %v; want %q", status, err, want)
		}
	}
	state := func() (attempts, revivals, runAfter int64) {
		t.Helper()
		if err := repo.Reader().QueryRowContext(ctx, `SELECT attempts,revivals,run_after FROM jobs WHERE id='j'`).Scan(&attempts, &revivals, &runAfter); err != nil {
			t.Fatal(err)
		}
		return
	}
	fail(now, "queued")
	fail(now, "queued") // budget used up: revived
	if attempts, revivals, runAfter := state(); attempts != 0 || revivals != 1 || runAfter != revive.UnixMilli() {
		t.Fatalf("revival state attempts=%d revivals=%d run_after=%d", attempts, revivals, runAfter)
	}
	if job, _ := repo.Claim(ctx, system.ClaimOptions{WorkerID: "w", Now: now, Lease: time.Minute, Priority: 1}); job != nil {
		t.Fatal("revived job ran before its revival time")
	}
	fail(revive, "queued")
	fail(revive, "dead")

	// A non-retryable failure is never revived.
	if err := repo.Enqueue(ctx, &system.Job{ID: "k", Kind: "test", Priority: 1, Payload: []byte(`{}`), Status: "queued", MaxAttempts: 3, MaxRevivals: 1, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	job, _ := repo.Claim(ctx, system.ClaimOptions{WorkerID: "w", Now: now, Lease: time.Minute, Priority: 1})
	if status, err := repo.Fail(ctx, job.ID, job.ClaimToken, "bad payload", now.UnixMilli(), revive.UnixMilli(), now.UnixMilli(), true); err != nil || status != "dead" {
		t.Fatalf("non-retryable = %q, %v", status, err)
	}
}

// A worker that stops renewing its lease on the last attempt is handled like a
// failure: revived once, then reported dead.
func TestExpiredLeaseOnLastAttemptRevivesThenDies(t *testing.T) {
	repo := system.NewJobRepo(testdb.Open(t))
	ctx := context.Background()
	now := time.Now()
	if err := repo.Enqueue(ctx, &system.Job{ID: "j", Kind: "extract_note", Priority: 1, Payload: []byte(`{"note_id":"n"}`), Status: "queued", MaxAttempts: 1, MaxRevivals: 1, RunAfter: now.UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	expire := func(at time.Time) []system.Job {
		t.Helper()
		if job, err := repo.Claim(ctx, system.ClaimOptions{WorkerID: "w", Now: at, Lease: time.Second, Priority: 1}); err != nil || job == nil {
			t.Fatalf("claim: %v %v", job, err)
		}
		later := at.Add(2 * time.Second)
		dead, err := repo.ReclaimExpiredLeases(ctx, later.UnixMilli(), later.Add(time.Hour).UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		return dead
	}
	if dead := expire(now); len(dead) != 0 {
		t.Fatalf("first expiry should revive, got dead %v", dead)
	}
	dead := expire(now.Add(time.Hour + 3*time.Second))
	if len(dead) != 1 || dead[0].Kind != "extract_note" || string(dead[0].Payload) != `{"note_id":"n"}` {
		t.Fatalf("dead jobs = %+v", dead)
	}
}
