package jobs

import (
	"context"

	"github.com/aleemkin/reka/internal/platform/postgres/db"
)

func BlockedJobs(ctx context.Context, database db.Database, tenant string) ([]string, error) {
	if database == nil {
		return []string{}, nil
	}
	rows, err := db.Bind(database.Reader()).QueryContext(ctx, `SELECT id::text,metadata->>'reka_blocked' FROM river_job WHERE args->>'tenant_id'=? AND state IN ('available','scheduled','retryable','running') AND COALESCE(metadata->>'reka_blocked','')<>'' ORDER BY created_at LIMIT 50`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, reason string
		if err := rows.Scan(&id, &reason); err != nil {
			return nil, err
		}
		out = append(out, id+": "+reason)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func (q *JobQueue) BlockedJobs(ctx context.Context, tenant string) ([]string, error) {
	if q == nil || q.Repo == nil {
		return []string{}, nil
	}
	return BlockedJobs(ctx, q.Repo.DB(), tenant)
}
