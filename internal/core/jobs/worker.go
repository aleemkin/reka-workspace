package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/platform/telemetry/sqlmetrics"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

type claimKey struct{}

func CurrentJob(ctx context.Context) *system.Job {
	j, _ := ctx.Value(claimKey{}).(*system.Job)
	return j
}
func CheckLease(ctx context.Context, repo *system.JobRepo) error {
	if j := CurrentJob(ctx); j != nil {
		return repo.AssertLease(ctx, j.ID, j.ClaimToken, time.Now().UnixMilli())
	}
	return nil
}

func (r *Runner) workerLoop(ctx context.Context, workerID string, priority int) {
	defer r.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		options := system.ClaimOptions{WorkerID: workerID, Now: time.Now(), Lease: defaultLease, Priority: priority}
		var job *system.Job
		var err error
		if r.Fair && priority < 2 {
			job, err = r.queue.Repo.ClaimFair(ctx, options)
		} else {
			job, err = r.queue.Repo.Claim(ctx, options)
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("job claim failed", "error", err)
		}
		if job != nil {
			r.processJob(r.workCtx, job)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-r.queue.NotifyChannel():
		case <-ticker.C:
		}
	}
}
func invoke(ctx context.Context, h Handler, payload []byte) (err error) {
	defer func() {
		if p := recover(); p != nil {
			telemetry.Event(ctx, "job.panic")
			slog.ErrorContext(ctx, "job handler panicked", "stack", string(debug.Stack()))
			err = fmt.Errorf("job handler panic: %T", p)
		}
	}()
	return h(ctx, payload)
}
func (r *Runner) processJob(ctx context.Context, job *system.Job) {
	h := r.getHandler(job.Kind)
	if h == nil {
		r.failJob(ctx, job, MarkNonRetryable(fmt.Errorf("no handler for kind %s", job.Kind)))
		return
	}
	ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": job.TraceParent, "tracestate": job.TraceState})
	ctx, finish := telemetry.Start(ctx, "job."+job.Kind)
	var result error
	defer func() { finish(result) }()
	jobCtx, cancel := context.WithCancel(context.WithValue(ctx, claimKey{}, job))
	defer cancel()
	var heartbeat sync.WaitGroup
	heartbeat.Add(1)
	go func() { defer heartbeat.Done(); r.heartbeatLoop(jobCtx, job, cancel) }()
	err := invoke(jobCtx, h, job.Payload)
	result = err
	handlerCanceled := jobCtx.Err() != nil
	cancel()
	heartbeat.Wait()
	// A canceled handler must never complete work after shutdown or lease loss.
	if handlerCanceled || ctx.Err() != nil || errors.Is(err, system.ErrLeaseLost) {
		// The handler and heartbeat have both stopped. A graceful cancellation
		// can hand its still-owned claim back immediately; another replica's
		// fresh token makes this a harmless no-op after lease loss.
		releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer release()
		now := time.Now().UnixMilli()
		if err := r.queue.Repo.Defer(releaseCtx, job.ID, job.ClaimToken, now, now); err != nil && !errors.Is(err, system.ErrLeaseLost) {
			slog.Error("cancelled job claim release failed", "job_id", job.ID)
		}
		return
	}
	if err != nil {
		r.failJob(ctx, job, err)
		return
	}
	finalCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if err := r.queue.Repo.Complete(finalCtx, job.ID, job.ClaimToken, time.Now().UnixMilli()); err != nil && !errors.Is(err, system.ErrLeaseLost) {
		slog.Error("job completion failed", "job_id", job.ID, "error", err)
	}
}
func (r *Runner) reclaimLoop(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.observeQueue(ctx)
			if _, err := r.queue.Repo.ReclaimExpiredLeases(ctx, time.Now().UnixMilli()); err != nil && ctx.Err() == nil {
				slog.Error("job lease reclamation failed", "error", err)
			}
		}
	}
}

func (r *Runner) observeQueue(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	r.observeScaling(ctx)
	sqlmetrics.DBPool(ctx, "writer", r.queue.Repo.DB().Writer().Stats())
	sqlmetrics.DBPool(ctx, "reader", r.queue.Repo.DB().Reader().Stats())
	rows, err := r.queue.Repo.Reader().QueryContext(ctx, `SELECT priority,COUNT(*),MIN(run_after) FROM jobs WHERE status='queued' AND run_after<=? AND blocked_reason='' GROUP BY priority`, time.Now().UnixMilli())
	if err != nil {
		return
	}
	defer rows.Close()
	counts := [3]int64{}
	ages := [3]float64{}
	for rows.Next() {
		var priority int
		var count, oldest int64
		if rows.Scan(&priority, &count, &oldest) != nil {
			return
		}
		if priority >= 0 && priority < 3 {
			counts[priority] = count
			ages[priority] = time.Since(time.UnixMilli(oldest)).Seconds()
		}
	}
	if rows.Err() != nil {
		return
	}
	for i, name := range []string{"interactive", "background", "maintenance"} {
		telemetry.Queue(ctx, name, counts[i], ages[i])
	}
}
