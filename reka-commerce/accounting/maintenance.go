package accounting

import (
	"context"
	"database/sql"
	"time"
)

// Maintain releases unresolved customer holds after 24 hours without estimating
// charges and removes completed-job response content after its retention window.
func (engine *Engine) Maintain(ctx context.Context, now time.Time) error {

	rows, err := engine.db.QueryContext(ctx, engine.Bind("SELECT DISTINCT h.tenant_id,h.id FROM commerce_holds h WHERE h.state='active' AND h.kind<>'refund' AND h.expires_at<=? ORDER BY h.tenant_id,h.id LIMIT 200"), now.UnixMilli())
	if err != nil {
		return err
	}
	type item struct{ tenant, id string }
	items := []item{}
	for rows.Next() {
		var i item
		if err = rows.Scan(&i.tenant, &i.id); err != nil {
			rows.Close()
			return err
		}
		items = append(items, i)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, i := range items {
		if err = engine.withTx(ctx, func(tx *sql.Tx) error {
			if _, err := engine.lockAccount(ctx, tx, i.tenant); err != nil {
				return err
			}
			h, err := engine.hold(ctx, tx, i.tenant, i.id)
			if err != nil {
				return err
			}
			if h.State != "active" {
				return nil
			}
			if err = engine.consumeHold(ctx, tx, h, 0); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_invocations SET billing_disposition='platform_expense' WHERE hold_id=? AND billing_disposition IN('unresolved','shadow_unresolved')"), i.id)
			return err
		}); err != nil {
			return err
		}
	}
	// Jobs are owned by Core and can be absent in isolated ledger tests.
	var jobsExists bool
	{
		err = engine.db.QueryRowContext(ctx, "SELECT to_regclass('jobs') IS NOT NULL").Scan(&jobsExists)
	}

	if err != nil {
		return err
	}
	if jobsExists {
		unusedRows, scanErr := engine.db.QueryContext(ctx, "SELECT h.tenant_id,h.id FROM commerce_holds h JOIN jobs j ON j.id=h.job_id WHERE h.kind='audio' AND h.state='active' AND j.status IN('done','dead') AND NOT EXISTS(SELECT 1 FROM commerce_invocations i WHERE i.hold_id=h.id) ORDER BY h.tenant_id,h.id LIMIT 200")
		if scanErr != nil {
			return scanErr
		}
		unused := []item{}
		for unusedRows.Next() {
			var i item
			if scanErr = unusedRows.Scan(&i.tenant, &i.id); scanErr != nil {
				unusedRows.Close()
				return scanErr
			}
			unused = append(unused, i)
		}
		scanErr = unusedRows.Err()
		unusedRows.Close()
		if scanErr != nil {
			return scanErr
		}
		for _, i := range unused {
			if err = engine.withTx(ctx, func(tx *sql.Tx) error {
				if _, err := engine.lockAccount(ctx, tx, i.tenant); err != nil {
					return err
				}
				h, err := engine.hold(ctx, tx, i.tenant, i.id)
				if err != nil {
					return err
				}
				if h.State != "active" {
					return nil
				}
				var invocations int
				if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COUNT(*) FROM commerce_invocations WHERE hold_id=?"), i.id).Scan(&invocations); err != nil {
					return err
				}
				if invocations > 0 {
					return nil
				}
				return engine.consumeHold(ctx, tx, h, 0)
			}); err != nil {
				return err
			}
		}
		_, err = engine.db.ExecContext(ctx, engine.Bind("UPDATE commerce_calls SET terminal_at=? WHERE terminal_at IS NULL AND job_id<>'' AND EXISTS(SELECT 1 FROM jobs WHERE jobs.id=commerce_calls.job_id AND jobs.status IN('done','dead'))"), now.UnixMilli())
		if err != nil {
			return err
		}
	}
	_, err = engine.db.ExecContext(ctx, engine.Bind("UPDATE commerce_calls SET response=NULL,state=CASE WHEN state='success' THEN 'expired' ELSE state END WHERE (terminal_at IS NOT NULL AND terminal_at<=?) OR (job_id='' AND created_at<=?)"), now.Add(-24*time.Hour).UnixMilli(), now.Add(-24*time.Hour).UnixMilli())
	return err
}
