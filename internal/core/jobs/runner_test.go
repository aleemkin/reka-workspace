package jobs

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/store/system"
)

func TestJobQueueAndRunner(t *testing.T) {
	fixture := newJobFixture(t)
	queue, runner := fixture.queue, fixture.runner

	var executed int32
	runner.RegisterHandler("test_task", func(ctx context.Context, payload []byte) error {
		atomic.AddInt32(&executed, 1)
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runner.Start(ctx)
	defer runner.Stop(context.Background())

	err := queue.EnqueueTx(ctx, queue.Repo, "test_task", 0, map[string]string{"foo": "bar"}, "dedupe-1", 0)
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	queue.Notify()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&executed) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if atomic.LoadInt32(&executed) != 1 {
		t.Errorf("job was not executed: executed = %d, want 1", atomic.LoadInt32(&executed))
	}
}

func TestJobDeduplication(t *testing.T) {
	fixture := newJobFixture(t)
	db, queue := fixture.database, fixture.queue

	ctx := context.Background()

	err := queue.EnqueueTx(ctx, queue.Repo, "dedupe_task", 1, "payload1", "unique-key", 0)
	if err != nil {
		t.Fatalf("Enqueue 1: %v", err)
	}
	queue.Notify()

	err = queue.EnqueueTx(ctx, queue.Repo, "dedupe_task", 1, "payload2", "unique-key", 0)
	if err != nil {
		t.Fatalf("Enqueue 2: %v", err)
	}
	queue.Notify()

	var count int
	err = db.Reader().QueryRow("SELECT COUNT(*) FROM jobs WHERE dedupe_key = 'unique-key'").Scan(&count)
	if err != nil {
		t.Fatalf("count jobs: %v", err)
	}

	if count != 1 {
		t.Errorf("expected 1 job due to deduplication, got %d", count)
	}
}

func TestJobSurvivesRestart(t *testing.T) {
	queue := newJobFixture(t).queue

	ctx := context.Background()

	err := queue.EnqueueTx(ctx, queue.Repo, "restart_task", 0, "payload", "", 0)
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	queue.Notify()

	runner1 := NewRunner(queue)
	entered := make(chan struct{})
	runner1.RegisterHandler("restart_task", func(ctx context.Context, _ []byte) error { close(entered); <-ctx.Done(); return ctx.Err() })
	runCtx, runCancel := context.WithCancel(ctx)
	runner1.Start(runCtx)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		runCancel()
		runner1.Stop(ctx)
		t.Fatal("first runner never acquired job")
	}
	runCancel()
	runner1.Stop(ctx)

	var executed int32
	runner2 := NewRunner(queue)
	runner2.RegisterHandler("restart_task", func(ctx context.Context, payload []byte) error {
		atomic.AddInt32(&executed, 1)
		return nil
	})

	runCtx2, runCancel2 := context.WithCancel(ctx)
	defer runCancel2()
	runner2.Start(runCtx2)
	defer runner2.Stop(ctx)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&executed) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if atomic.LoadInt32(&executed) != 1 {
		t.Errorf("job failed to execute after restart: count = %d, want 1", atomic.LoadInt32(&executed))
	}
}

func TestPanicIsolatedAndLeaseFenced(t *testing.T) {
	fixture := newJobFixture(t)
	database, queue, runner := fixture.database, fixture.queue, fixture.runner
	ran := make(chan struct{}, 1)
	runner.RegisterHandler("panic", func(context.Context, []byte) error { panic("payload must not be logged") })
	runner.RegisterHandler("healthy", func(context.Context, []byte) error { ran <- struct{}{}; return nil })
	if err := queue.EnqueueTx(context.Background(), queue.Repo, "panic", 0, nil, "", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	if err := queue.EnqueueTx(context.Background(), queue.Repo, "healthy", 0, nil, "", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.Start(ctx)
	defer runner.Stop(context.Background())
	select {
	case <-ran:
	case <-time.After(3 * time.Second):
		t.Fatal("panic prevented subsequent work")
	}
	deadline := time.Now().Add(time.Second)
	for {
		var attempts int
		var status string
		if err := database.Reader().QueryRow("SELECT attempts,status FROM jobs WHERE kind='panic'").Scan(&attempts, &status); err != nil {
			t.Fatal(err)
		}
		if attempts == 1 && status == "queued" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("panic was not retryable: %s %d", status, attempts)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestClaimEligibilityAndStaleTokens(t *testing.T) {
	repo := newJobFixture(t).repo
	ctx := context.Background()
	now := time.Now()
	job := &system.Job{ID: "delayed", Kind: "test", Priority: 1, Status: "queued", MaxAttempts: 3, RunAfter: now.Add(time.Minute).UnixMilli(), CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli()}
	if err := repo.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	first, err := repo.Claim(ctx, system.ClaimOptions{WorkerID: "first", Now: now, Lease: time.Second, Priority: 1})
	if err != nil || first != nil {
		t.Fatalf("claimed delayed job: %v %v", first, err)
	}
	first, err = repo.Claim(ctx, system.ClaimOptions{WorkerID: "first", Now: now.Add(time.Minute), Lease: time.Second, Priority: 1})
	if err != nil || first == nil {
		t.Fatal(err)
	}
	if first.LeaseUntil != now.Add(time.Minute+time.Second).UnixMilli() {
		t.Fatal("wrong lease duration")
	}
	later := now.Add(time.Minute + 2*time.Second)
	if _, err := repo.ReclaimExpiredLeases(ctx, later.UnixMilli(), later.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	second, err := repo.Claim(ctx, system.ClaimOptions{WorkerID: "second", Now: later, Lease: time.Minute, Priority: 1})
	if err != nil || second == nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, first.ID, first.ClaimToken, later.UnixMilli()); err != system.ErrLeaseLost {
		t.Fatalf("stale completion %v", err)
	}
	if err := repo.ExtendLease(ctx, first.ID, first.ClaimToken, later.Add(time.Hour).UnixMilli(), later.UnixMilli()); err != system.ErrLeaseLost {
		t.Fatalf("stale heartbeat %v", err)
	}
	if err := repo.Complete(ctx, second.ID, second.ClaimToken, later.UnixMilli()); err != nil {
		t.Fatal(err)
	}
}

func TestStopDeadlineBoundsBlockedDatabaseCleanup(t *testing.T) {
	fixture := newJobFixture(t)
	database, runner := fixture.database, fixture.runner
	// Occupy the only connection so shutdown cleanup must wait for its context.
	database.Writer().SetMaxOpenConns(1)
	tx, err := database.Writer().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	runner.Stop(ctx)
	if ctx.Err() != context.DeadlineExceeded {
		t.Fatal("cleanup did not encounter the blocked pool")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("shutdown ignored deadline: %s", elapsed)
	}
}

type quotaWait struct{ until time.Time }

func (e quotaWait) Error() string      { return "quota exhausted" }
func (e quotaWait) RetryAt() time.Time { return e.until }

func TestWrappedQuotaDeferralDoesNotSpendRetry(t *testing.T) {
	fixture := newJobFixture(t)
	database, queue, runner := fixture.database, fixture.queue, fixture.runner
	retryAt := time.Now().Add(time.Minute).Truncate(time.Millisecond)
	runner.RegisterHandler("quota", func(context.Context, []byte) error {
		return fmt.Errorf("provider request: %w", quotaWait{retryAt})
	})
	if err := queue.EnqueueTx(context.Background(), queue.Repo, "quota", 0, nil, "", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	runner.Start(context.Background())
	defer runner.Stop(context.Background())
	deadline := time.Now().Add(3 * time.Second)
	for {
		var status string
		var attempts int
		var runAfter int64
		if err := database.Reader().QueryRow("SELECT status,attempts,run_after FROM jobs WHERE kind='quota'").Scan(&status, &attempts, &runAfter); err != nil {
			t.Fatal(err)
		}
		if status == "queued" && runAfter == retryAt.UnixMilli() {
			if attempts != 0 {
				t.Fatalf("quota deferral spent retry: %d", attempts)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("wrapped quota not deferred: status=%s attempts=%d run_after=%d", status, attempts, runAfter)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDrainFinishesActiveWorkBeforeStopping(t *testing.T) {
	fixture := newJobFixture(t)
	database, queue, runner := fixture.database, fixture.queue, fixture.runner
	entered, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	runner.RegisterHandler("drain_fixture", func(ctx context.Context, _ []byte) error {
		close(entered)
		select {
		case <-release:
			result <- nil
			return nil
		case <-ctx.Done():
			result <- ctx.Err()
			return ctx.Err()
		}
	})
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.Start(runCtx)
	if err := queue.EnqueueTx(context.Background(), queue.Repo, "drain_fixture", 0, nil, "", 0); err != nil {
		t.Fatal(err)
	}
	queue.Notify()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker never started")
	}
	runner.Drain()
	// Claim cancellation must not cancel the task context.
	select {
	case err := <-result:
		t.Fatal("drain interrupted active work", err)
	default:
	}
	close(release)
	stopCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	runner.Stop(stopCtx)
	if err := <-result; err != nil {
		t.Fatal("active task cancelled", err)
	}
	var state, version string
	if err := database.Reader().QueryRow("SELECT status,task_version FROM jobs WHERE kind='drain_fixture'").Scan(&state, &version); err != nil || state != "done" || version != learning.TaskVersion {
		t.Fatal("drained task did not commit its versioned result", state, version, err)
	}
}
