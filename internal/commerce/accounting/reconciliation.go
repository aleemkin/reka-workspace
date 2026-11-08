package accounting

import (
	"context"
	"database/sql"
	"time"
)

// claimReconciliation rotates a bounded batch durably, so an unpaid order or
// poison event cannot monopolize every replica's reconciliation loop. The
// financial operations remain independently idempotent if a batch outlives its lease.
func (engine *Engine) claimReconciliation(ctx context.Context, table, predicate string, limit int) ([]string, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	ids := []string{}
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		now := time.Now()
		q := "SELECT id FROM " + table + " WHERE " + predicate + " AND next_attempt<=? ORDER BY next_attempt,created_at,id LIMIT ? FOR UPDATE SKIP LOCKED"
		rows, err := tx.QueryContext(ctx, engine.Bind(q), now.UnixMilli(), limit)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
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
		for _, id := range ids {
			if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE "+table+" SET next_attempt=? WHERE id=?"), now.Add(time.Minute).UnixMilli(), id); err != nil {
				return err
			}
		}
		return nil
	})
	return ids, err
}

// ReconciliationOutstanding checks durable uncertainty without claiming work or
// hiding records beyond a reconciler's current batch.
func (engine *Engine) ReconciliationOutstanding(ctx context.Context) (unresolvedOrders, unknownRefunds, pendingEvents int64, err error) {

	err = engine.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM commerce_checkouts WHERE COALESCE(order_id,'')=''),
		(SELECT COUNT(*) FROM commerce_refunds WHERE state='unknown'),
		(SELECT COUNT(*) FROM commerce_webhooks WHERE state='pending')`).Scan(&unresolvedOrders, &unknownRefunds, &pendingEvents)
	return
}
