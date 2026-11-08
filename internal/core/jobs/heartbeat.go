package jobs

import (
	"context"
	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"time"
)

func (r *Runner) heartbeatLoop(ctx context.Context, j *system.Job, cancel context.CancelFunc) {
	ticker := time.NewTicker(heartbeatPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			beatCtx, done := context.WithTimeout(ctx, 5*time.Second)
			err := r.queue.Repo.ExtendLease(beatCtx, j.ID, j.ClaimToken, time.Now().Add(defaultLease).UnixMilli(), time.Now().UnixMilli())
			done()
			if err != nil {
				telemetry.Event(ctx, "lease.lost")
				cancel()
				return
			}
		}
	}
}
