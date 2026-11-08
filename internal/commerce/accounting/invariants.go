package accounting

import (
	"context"
	"fmt"
)

func (engine *Engine) CheckInvariants(ctx context.Context) error {

	var violations int
	for _, query := range []string{
		"SELECT COUNT(*) FROM (SELECT journal_id FROM commerce_entries GROUP BY journal_id HAVING SUM(amount_units)<>0) x",
		"SELECT COUNT(*) FROM commerce_accounts a WHERE a.balance_units<>COALESCE((SELECT SUM(amount_units) FROM commerce_entries WHERE account='customer:'||a.tenant_id),0)",
		"SELECT COUNT(*) FROM commerce_accounts a WHERE a.reserved_units<>COALESCE((SELECT SUM(amount_units) FROM commerce_holds h WHERE h.tenant_id=a.tenant_id AND state='active'),0)",
		"SELECT COUNT(*) FROM commerce_accounts a WHERE a.balance_units<>COALESCE((SELECT SUM(remaining_units) FROM commerce_funding_lots l WHERE l.tenant_id=a.tenant_id),0)",
		"SELECT COUNT(*) FROM commerce_funding_lots l WHERE l.reserved_units<>COALESCE((SELECT SUM(a.amount_units) FROM commerce_hold_lots a JOIN commerce_holds h ON h.id=a.hold_id WHERE a.lot_id=l.id AND h.state='active'),0)",
		"SELECT COUNT(*) FROM commerce_holds h WHERE h.amount_units<>COALESCE((SELECT SUM(amount_units) FROM commerce_hold_lots WHERE hold_id=h.id),0)",
	} {
		if err := engine.db.QueryRowContext(ctx, query).Scan(&violations); err != nil {
			return err
		}
		if violations != 0 {
			return fmt.Errorf("commerce invariant violation: %d records", violations)
		}
	}
	return nil
}
