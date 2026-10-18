package jobs

import (
	"context"

	"github.com/aleemkin/reka/internal/platform/telemetry"
)

func (r *Runner) observeScaling(ctx context.Context) {
	stats := r.collectScaling(ctx)
	telemetry.Scaling(ctx, stats.demand, stats.headroom, stats.blocked, stats.future)
}

type scalingStats struct{ demand, headroom, blocked, future int64 }

func (r *Runner) collectScaling(ctx context.Context) scalingStats {
	reader := r.queue.Repo.SQL()
	var demand, blocked, future int64
	err := reader.QueryRowContext(ctx, `SELECT
 COUNT(*) FILTER(WHERE state='running' OR (state IN ('available','scheduled','retryable') AND scheduled_at<=now() AND COALESCE(metadata->>'reka_blocked','')='')),
 COUNT(*) FILTER(WHERE state IN ('available','scheduled','retryable') AND COALESCE(metadata->>'reka_blocked','')<>''),
 COUNT(*) FILTER(WHERE state IN ('scheduled','retryable') AND scheduled_at>now() AND COALESCE(metadata->>'reka_blocked','')='')
 FROM river_job WHERE kind='reka_learning'`).Scan(&demand, &blocked, &future)
	if err != nil {
		return scalingStats{}
	}
	headroom := int64(0)
	if demand > 0 {
		headroom = 1
	}
	return scalingStats{demand, headroom, blocked, future}
}
