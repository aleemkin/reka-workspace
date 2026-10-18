package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/platform/telemetry/sqlmetrics"
)

type claimKey struct{}

func CurrentJob(ctx context.Context) *system.Job {
	j, _ := ctx.Value(claimKey{}).(*system.Job)
	return j
}
func CheckClaim(ctx context.Context, repo *system.JobRepo) error {
	if j := CurrentJob(ctx); j != nil {
		return repo.AssertClaim(ctx, j.ID, j.ClaimToken)
	}
	return nil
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
func (r *Runner) observeQueue(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	r.observeScaling(ctx)
	sqlmetrics.DBPool(ctx, "writer", r.queue.Repo.DB().Writer().Stats())
	sqlmetrics.DBPool(ctx, "reader", r.queue.Repo.DB().Reader().Stats())
	rows, err := r.queue.Repo.SQL().QueryContext(ctx, `SELECT queue,COUNT(*),MIN(scheduled_at) FROM river_job WHERE kind='reka_learning' AND state IN ('available','scheduled','retryable') AND scheduled_at<=now() AND COALESCE(metadata->>'reka_blocked','')='' GROUP BY queue`)
	if err != nil {
		return
	}
	defer rows.Close()
	counts := map[string]int64{}
	ages := map[string]float64{}
	for rows.Next() {
		var name string
		var count int64
		var oldest time.Time
		if rows.Scan(&name, &count, &oldest) != nil {
			return
		}
		counts[name], ages[name] = count, time.Since(oldest).Seconds()
	}
	if rows.Err() != nil {
		return
	}
	for _, name := range queueNames {
		telemetry.Queue(ctx, name, counts[name], ages[name])
	}
}
