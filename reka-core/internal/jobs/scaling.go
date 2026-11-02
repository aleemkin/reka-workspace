package jobs

import (
	"context"
	"time"

	"github.com/aleemkin/reka-platform/telemetry"
)

// These gauges describe the shared queue. Scrapers must use max across units,
// never sum. Missing storage/quota information disables scale-out safely.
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
	headroom := int64(0)
	{
		pacific, err := time.LoadLocation("America/Los_Angeles")
		if err != nil {
			return scalingStats{demand: demand, billing: billing, future: future}
		}
		local := now.In(pacific)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, pacific).UnixMilli()
		var permitted int64
		err = reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM llm_project_limits l JOIN llm_project_quota q ON q.project=l.project AND q.model=l.model
 WHERE l.rpm>0 AND q.next_at<=? AND (l.tpm=0 OR q.minute_at<>? OR q.minute_tokens<l.tpm)
 AND (l.rpd=0 OR q.day_at<>? OR q.day_requests<l.rpd) AND (l.tpd=0 OR q.day_at<>? OR q.day_tokens<l.tpd)
 AND EXISTS(SELECT 1 FROM jobs j WHERE j.priority<2 AND j.model=l.model AND j.status='queued' AND j.run_after<=? AND j.blocked_reason='')`, ms+60000, now.Truncate(time.Minute).UnixMilli(), day, day, ms).Scan(&permitted)
		if err == nil && permitted > 0 {
			headroom = 1
		}
		// ASR pressure cannot amplify a fixed fleet admission ceiling. It only
		// suppresses demand consisting entirely of audio work, not useful LLM work.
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
	}
	return scalingStats{demand, headroom, billing, future}
}
