package jobs

import (
	"context"
	"time"

	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// These gauges describe the shared queue. Scrapers must use max across units,
// never sum. Missing storage information disables scale-out safely.
func (r *Runner) observeScaling(ctx context.Context) {
	stats := r.collectScaling(ctx)
	telemetry.Scaling(ctx, stats.demand, stats.headroom, stats.billing, stats.future)
}

type scalingStats struct{ demand, headroom, billing, future int64 }

func (r *Runner) collectScaling(ctx context.Context) scalingStats {
	reader := r.queue.Repo.Reader()
	now := time.Now()
	ms := now.UnixMilli()
	var demand, billing, future int64
	err := reader.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(CASE WHEN priority<2 AND ((status='queued' AND run_after<=? AND blocked_reason='') OR (status='running' AND lease_until>?)) THEN 1 ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN status='queued' AND blocked_reason IN ('billing_required','upstream_outcome_unresolved') THEN 1 ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN status='queued' AND blocked_reason='' AND run_after>? THEN 1 ELSE 0 END),0) FROM jobs`, ms, ms, ms).Scan(&demand, &billing, &future)
	if err != nil {
		return scalingStats{}
	}
	// Workers AI capacity is shared across accounts and admitted by Commerce,
	// so ready work is always useful headroom, except when it is entirely audio
	// work and every fleet-wide audio slot is in use.
	headroom := int64(0)
	if demand > 0 {
		headroom = 1
	}
	var nonAudio int64
	if err := reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE priority<2 AND kind<>'transcribe_attempt' AND ((status='queued' AND run_after<=? AND blocked_reason='') OR (status='running' AND lease_until>?))`, ms, ms).Scan(&nonAudio); err != nil {
		headroom = 0
	} else if nonAudio == 0 {
		var active int64
		limit := r.AudioLimit
		if limit <= 0 {
			limit = 2
		}
		if err := reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM audio_admission_leases WHERE expires_at>?`, ms).Scan(&active); err != nil || active >= int64(limit) {
			headroom = 0
		}
	}
	return scalingStats{demand, headroom, billing, future}
}
