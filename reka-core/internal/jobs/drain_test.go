package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/store/system"
)

func TestDrainFinishesActiveWorkBeforeStopping(t *testing.T) {
	database := setupTestDB(t)
	queue := jobs.NewJobQueue(system.NewJobRepo(database))
	runner := jobs.NewRunner(queue)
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
	if err := queue.Enqueue(context.Background(), "drain_fixture", 0, nil, "", 0); err != nil {
		t.Fatal(err)
	}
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
	if err := database.Reader().QueryRow("SELECT status,task_version FROM jobs WHERE kind='drain_fixture'").Scan(&state, &version); err != nil || state != "done" || version != "learning-v2" {
		t.Fatal("drained task did not commit its versioned result", state, version, err)
	}
}
