package jobs

import (
	"context"
	"database/sql"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

func ResumeTenantTx(ctx context.Context, pool *sql.DB, tx *sql.Tx, tenant string, reasons ...string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM river_job WHERE args->>'tenant_id'=$1 AND metadata->>'reka_blocked'=ANY($2::text[]) AND state IN ('scheduled','retryable') FOR UPDATE`, tenant, reasons)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	client, err := river.NewClient(riverdatabasesql.New(pool), &river.Config{})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE river_job SET metadata=metadata-'reka_blocked' WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := client.JobRetryTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}
