package jobs

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
)

// BlockedJobs retrieves up to 50 jobs with non-empty blocked reasons for the tenant.
func BlockedJobs(ctx context.Context, database db.Database, tenant string) ([]string, error) {
	if database == nil {
		return []string{}, nil
	}
	rows, err := db.Bind(database.Reader()).QueryContext(ctx, `SELECT id,blocked_reason FROM jobs WHERE tenant_id=? AND blocked_reason<>'' ORDER BY created_at LIMIT 50`, tenant)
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

// BlockedJobs retrieves up to 50 jobs with non-empty blocked reasons for the tenant using the queue's database.
func (q *JobQueue) BlockedJobs(ctx context.Context, tenant string) ([]string, error) {
	if q == nil || q.Repo == nil {
		return []string{}, nil
	}
	return BlockedJobs(ctx, q.Repo.DB(), tenant)
}
