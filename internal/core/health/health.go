// Package health detects operational failures that do not stop the services
// but waste money or leave work stuck: failing Workers AI calls, exhausted
// accounts, dead or blocked jobs, and a queue that is not moving.
package health

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Finding is one condition an operator should act on.
type Finding struct {
	Check  string `json:"check"`
	Detail string `json:"detail"`
}

// Thresholds over the trailing window. A check fires only with enough
// traffic to be meaningful.
const (
	Window             = time.Hour
	minCallsForRatio   = 10
	failureRatio       = 0.5
	stuckAfter         = time.Hour
	unresolvedAfter    = 20 * time.Minute
	learningJobsFilter = `kind IN ('extract_note','generate_questions','evaluate_attempt')`
)

// Check runs every health query against the shared database at now.
func Check(ctx context.Context, db *sql.DB, now time.Time) ([]Finding, error) {
	var findings []Finding
	since := now.Add(-Window).UnixMilli()

	var calls, failed int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE outcome='failed') FROM workers_ai_calls WHERE reserved_at>=$1`, since).Scan(&calls, &failed); err != nil {
		return nil, fmt.Errorf("workers ai calls: %w", err)
	}
	if calls >= minCallsForRatio && float64(failed) >= failureRatio*float64(calls) {
		findings = append(findings, Finding{"workers_ai_failures", fmt.Sprintf("%d of %d Workers AI calls failed in the last hour", failed, calls)})
	}

	var unresolved int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workers_ai_calls WHERE outcome='unknown' AND reserved_at<$1`, now.Add(-unresolvedAfter).UnixMilli()).Scan(&unresolved); err != nil {
		return nil, fmt.Errorf("unresolved calls: %w", err)
	}
	if unresolved > 0 {
		findings = append(findings, Finding{"workers_ai_unresolved", fmt.Sprintf("%d Workers AI calls have had no outcome for over %s; commerce should have expired them", unresolved, unresolvedAfter)})
	}

	var active, cooling int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE cooldown_until>$1) FROM workers_ai_accounts WHERE active=1`, now.UnixMilli()).Scan(&active, &cooling); err != nil {
		return nil, fmt.Errorf("accounts: %w", err)
	}
	if active > 0 && cooling == active {
		findings = append(findings, Finding{"workers_ai_no_capacity", fmt.Sprintf("all %d Workers AI accounts are cooling down; learning work is waiting", active)})
	}

	var dead int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status='dead' AND updated_at>=$1`, since).Scan(&dead); err != nil {
		return nil, fmt.Errorf("dead jobs: %w", err)
	}
	if dead > 0 {
		findings = append(findings, Finding{"jobs_dead", fmt.Sprintf("%d jobs failed permanently in the last hour", dead)})
	}

	var blocked int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status='queued' AND blocked_reason<>'' AND blocked_reason<>'billing_required' AND created_at<$1`, now.Add(-stuckAfter).UnixMilli()).Scan(&blocked); err != nil {
		return nil, fmt.Errorf("blocked jobs: %w", err)
	}
	if blocked > 0 {
		findings = append(findings, Finding{"jobs_blocked", fmt.Sprintf("%d jobs have been blocked for over an hour", blocked)})
	}

	var waiting int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status='queued' AND blocked_reason='' AND run_after<$1 AND `+learningJobsFilter, now.Add(-stuckAfter).UnixMilli()).Scan(&waiting); err != nil {
		return nil, fmt.Errorf("queue: %w", err)
	}
	if waiting > 0 && cooling < active {
		findings = append(findings, Finding{"queue_stalled", fmt.Sprintf("%d learning jobs have been due for over an hour while Workers AI capacity is available; workers may be down", waiting)})
	}
	return findings, nil
}
