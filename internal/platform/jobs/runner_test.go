package jobs

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type quotaWait struct{ until time.Time }

func (e quotaWait) Error() string      { return "quota exhausted" }
func (e quotaWait) RetryAt() time.Time { return e.until }

func TestProviderFailuresKeepTheirRetryPolicy(t *testing.T) {
	now := time.Now().UTC()
	nextDay := now.Truncate(24 * time.Hour).Add(24 * time.Hour)
	quota := now.Add(time.Minute).Truncate(time.Millisecond)
	for _, tc := range []struct {
		name, state string
		failure     error
		revival     bool
		wantAttempt int
		runAt       time.Time
	}{
		{"daily revival", "retryable", errors.New("provider unavailable"), true, 3, nextDay},
		{"quota", "scheduled", fmt.Errorf("upstream: %w", quotaWait{quota}), false, 0, quota},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newJobFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			f.runner.RegisterHandler("fixture", func(context.Context, []byte) error { return tc.failure })
			if err := f.queue.EnqueueTx(ctx, f.repo, "fixture", 0, nil, "", 0); err != nil {
				t.Fatal(err)
			}
			if tc.revival {
				if _, err := f.database.Writer().ExecContext(ctx, `UPDATE river_job SET attempt=2,max_attempts=6,args=jsonb_set(args,'{daily_revival}','true')`); err != nil {
					t.Fatal(err)
				}
			}
			f.runner.Start(ctx)
			defer f.runner.Stop(context.Background())
			if err := f.runner.StartError(); err != nil {
				t.Fatal(err)
			}
			for ctx.Err() == nil {
				var state string
				var attempt int
				var scheduled time.Time
				if err := f.database.Reader().QueryRowContext(ctx, "SELECT state,attempt,scheduled_at FROM river_job").Scan(&state, &attempt, &scheduled); err != nil {
					t.Fatal(err)
				}
				if state == tc.state && attempt == tc.wantAttempt && scheduled.Sub(tc.runAt).Abs() < 100*time.Millisecond {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatal("job did not reach its expected retry state")
		})
	}
}

func TestDrainFinishesActiveWorkBeforeStopping(t *testing.T) {
	f := newJobFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	finished := make(chan error, 1)
	f.runner.RegisterHandler("drain", func(ctx context.Context, _ []byte) error {
		close(entered)
		select {
		case <-release:
			finished <- nil
			return nil
		case <-ctx.Done():
			finished <- ctx.Err()
			return ctx.Err()
		}
	})
	if err := f.queue.EnqueueTx(ctx, f.repo, "drain", 0, nil, "", 0); err != nil {
		t.Fatal(err)
	}
	f.runner.Start(ctx)
	if err := f.runner.StartError(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("job never started")
	}
	f.runner.Drain()
	close(release)
	f.runner.Stop(ctx)
	if len(finished) != 1 || <-finished != nil {
		t.Fatal("active job failed during drain")
	}
	var state, version string
	err := f.database.Reader().QueryRow("SELECT state,args->>'task_version' FROM river_job").Scan(&state, &version)
	if err != nil || state != "completed" || version != fixtureVersion {
		t.Fatalf("drained job: state=%s version=%s err=%v", state, version, err)
	}
}
