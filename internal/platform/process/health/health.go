package health

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Finding struct {
	Check  string `json:"check"`
	Detail string `json:"detail"`
}

const (
	Window             = time.Hour
	stuckAfter         = time.Hour
	learningJobsFilter = `args->>'task' IN ('extract_note','generate_questions','evaluate_attempt')`
)

func Check(ctx context.Context, db *sql.DB, now time.Time) ([]Finding, error) {
	var findings []Finding
	since := now.Add(-Window).UnixMilli()

	var dead int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM river_job WHERE kind='reka_learning' AND state IN ('discarded','cancelled') AND finalized_at>=to_timestamp($1::double precision/1000)`, since).Scan(&dead); err != nil {
		return nil, fmt.Errorf("dead jobs: %w", err)
	}
	if dead > 0 {
		findings = append(findings, Finding{"jobs_dead", fmt.Sprintf("%d jobs failed permanently in the last hour", dead)})
	}

	var blocked int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM river_job WHERE kind='reka_learning' AND state IN ('scheduled','retryable') AND COALESCE(metadata->>'reka_blocked','')<>'' AND created_at<to_timestamp($1::double precision/1000)`, now.Add(-stuckAfter).UnixMilli()).Scan(&blocked); err != nil {
		return nil, fmt.Errorf("blocked jobs: %w", err)
	}
	if blocked > 0 {
		findings = append(findings, Finding{"jobs_blocked", fmt.Sprintf("%d jobs have been blocked for over an hour", blocked)})
	}

	var waiting int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM river_job WHERE kind='reka_learning' AND state IN ('available','scheduled','retryable') AND COALESCE(metadata->>'reka_blocked','')='' AND scheduled_at<to_timestamp($1::double precision/1000) AND `+learningJobsFilter, now.Add(-stuckAfter).UnixMilli()).Scan(&waiting); err != nil {
		return nil, fmt.Errorf("queue: %w", err)
	}
	if waiting > 0 {
		findings = append(findings, Finding{"queue_stalled", fmt.Sprintf("%d learning jobs have been due for over an hour workers may be down", waiting)})
	}
	return findings, nil
}
