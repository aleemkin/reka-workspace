// Package jobs coordinates asynchronous background tasks using the River job queue.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// workArgs encapsulates the arguments serialized into river_job payload for asynchronous processing.
type workArgs struct {
	Task          string            `json:"task"`
	Payload       json.RawMessage   `json:"payload"`
	Tenant        string            `json:"tenant_id"`
	Configuration string            `json:"configuration"`
	Version       string            `json:"task_version"`
	Dedupe        string            `json:"dedupe_key" river:"unique"`
	DailyRevival  bool              `json:"daily_revival"`
	Trace         map[string]string `json:"trace,omitempty"`
}

// Kind returns the unique River job kind identifier.
func (workArgs) Kind() string { return "reka_learning" }

const TranscriptionQueue = 2

var queueNames = [...]string{"interactive", "background", "transcription"}

// startRiver initializes the River queue client, registers worker pools, and begins processing.
func (r *Runner) startRiver(ctx context.Context) error {
	workers := river.NewWorkers()
	river.AddWorker(workers, &learningWorker{runner: r})
	queues := make(map[string]river.QueueConfig)
	for i, name := range queueNames {
		if r.Pools[i] > 0 {
			queues[name] = river.QueueConfig{MaxWorkers: r.Pools[i]}
		}
	}
	client, err := river.NewClient(riverdatabasesql.New(r.queue.Repo.DB().Writer()), &river.Config{Workers: workers, Queues: queues, JobTimeout: 16 * time.Minute, RescueStuckJobsAfter: 17 * time.Minute})
	if err != nil {
		return err
	}
	r.client = client
	if err := client.Start(ctx); err != nil {
		return err
	}
	r.observeQueue(ctx)
	return nil
}

// learningWorker implements river.Worker for learning tasks.
type learningWorker struct {
	river.WorkerDefaults[workArgs]
	runner *Runner
}

// NextRetry computes custom backoff scheduling for jobs flagged with DailyRevival.
func (w *learningWorker) NextRetry(task *river.Job[workArgs]) time.Time {
	if task.Args.DailyRevival && task.Attempt == 3 {
		return time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	}
	return time.Time{}
}

// Work processes an incoming background task with claim token verification, distributed tracing, and retry handling.
func (w *learningWorker) Work(ctx context.Context, task *river.Job[workArgs]) (workErr error) {
	defer w.runner.observeQueue(context.WithoutCancel(ctx))
	job := &system.Job{ID: strconv.FormatInt(task.ID, 10), Pool: task.Queue, Kind: task.Args.Task, Payload: task.Args.Payload, TenantID: task.Args.Tenant, TaskVersion: task.Args.Version, AIConfiguration: task.Args.Configuration, ClaimToken: rand.Text()}
	result, err := w.runner.queue.Repo.SQL().ExecContext(ctx, `UPDATE river_job SET metadata=(metadata-'reka_blocked')||jsonb_build_object('reka_claim',?::text) WHERE id=? AND state='running' AND attempt=?`, job.ClaimToken, task.ID, task.Attempt)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return river.JobCancel(system.ErrClaimLost)
	}
	ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(task.Args.Trace))
	ctx, finish := telemetry.Start(ctx, "job."+job.Kind)
	defer func() { finish(workErr) }()
	ctx = context.WithValue(ctx, claimKey{}, job)
	handler := w.runner.getHandler(job.Kind)
	if handler == nil {
		err = MarkNonRetryable(errors.New("unknown learning task"))
	} else {
		err = invoke(ctx, handler, job.Payload)
	}
	if err == nil {
		return nil
	}
	var deferred interface{ RetryAt() time.Time }
	if errors.As(err, &deferred) {
		reason := ""
		var paused interface{ PauseReason() string }
		if errors.As(err, &paused) {
			reason = paused.PauseReason()
		}
		updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, updateErr := w.runner.queue.Repo.SQL().ExecContext(updateCtx, `UPDATE river_job SET metadata=metadata||jsonb_build_object('reka_blocked',?::text) WHERE id=? AND state='running' AND metadata->>'reka_claim'=?`, reason, task.ID, job.ClaimToken); updateErr != nil {
			return updateErr
		}
		return river.JobSnooze(max(time.Second, time.Until(deferred.RetryAt())))
	}
	if ctx.Err() != nil {
		return err
	}
	if IsNonRetryable(err) || task.Attempt >= task.MaxAttempts {
		slog.ErrorContext(ctx, "learning job failed permanently", "job_id", job.ID, "task", job.Kind, "attempt", task.Attempt, "error", err)
		finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		w.runner.died(finalCtx, job)
		return river.JobCancel(errors.New("learning task failed"))
	}
	return errors.New("learning task temporarily unavailable")
}
