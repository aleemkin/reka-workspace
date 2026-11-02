package accounting

import (
	"context"
)

func (engine *Engine) ListReceipts(ctx context.Context, tenant string, pagination Page) ([]Receipt, error) {

	limit, before := page(pagination)
	q := "SELECT id,payment_id,amount_paise,currency,merchant_name,merchant_status,created_at FROM commerce_receipts WHERE tenant_id=?"
	args := []any{tenant}
	if before != "" {
		q += " AND (created_at,id)<(SELECT created_at,id FROM commerce_receipts WHERE id=? AND tenant_id=?)"
		args = append(args, before, tenant)
	}
	q += " ORDER BY created_at DESC,id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := engine.db.QueryContext(ctx, engine.Bind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Receipt{}
	for rows.Next() {
		var receipt Receipt
		if err = rows.Scan(&receipt.ID, &receipt.PaymentID, &receipt.AmountPaise, &receipt.Currency, &receipt.MerchantName, &receipt.MerchantStatus, &receipt.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, receipt)
	}
	return out, rows.Err()
}
