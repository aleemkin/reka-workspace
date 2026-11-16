package accounting

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/money"
)

const refundCols = "id,tenant_id,payment_id,amount_paise,COALESCE(gateway_refund_id,''),state,created_at"

func scanRefund(row interface{ Scan(...any) error }) (Refund, error) {
	var refund Refund
	err := row.Scan(&refund.ID, &refund.TenantID, &refund.PaymentID, &refund.AmountPaise, &refund.GatewayRefundID, &refund.State, &refund.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return refund, err
}

func (engine *Engine) PrepareRefund(ctx context.Context, tenant, key, payment string, paise int64) (Refund, error) {

	var out Refund
	if key == "" || payment == "" || paise <= 0 {
		return out, errors.New("invalid refund")
	}
	amount, err := money.Multiply(paise, UnitsPerPaise)
	if err != nil {
		return out, err
	}
	err = engine.withTx(ctx, func(tx *sql.Tx) error {
		balance, err := engine.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if balance.Suspended {
			return ErrSuspended
		}
		out, err = scanRefund(tx.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE tenant_id=? AND idempotency_key=?"), tenant, key))
		if err == nil {
			if out.PaymentID != payment || out.AmountPaise != paise {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var count int
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COUNT(*) FROM commerce_refunds WHERE payment_id=? AND state IN('pending','unknown')"), payment).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		var paid, refunded, disputed int64
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT amount_paise FROM commerce_checkouts WHERE payment_id=? AND tenant_id=? AND state='captured' AND environment=?"), payment, tenant, engine.cfg.Environment).Scan(&paid); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COALESCE(SUM(amount_paise),0) FROM commerce_refunds WHERE payment_id=? AND state<>'failed'"), payment).Scan(&refunded); err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COALESCE(SUM(amount_paise),0) FROM commerce_disputes WHERE payment_id=? AND state='lost'"), payment).Scan(&disputed); err != nil {
			return err
		}
		if refunded > paid || disputed > paid-refunded || paise > paid-refunded-disputed {
			return ErrBillingRequired
		}
		hold, err := engine.createHold(ctx, tx, balance, "refund:"+key, "refund", amount, "", payment)
		if err != nil {
			return err
		}
		out = Refund{ID: uid(), TenantID: tenant, PaymentID: payment, AmountPaise: paise, State: "unknown", CreatedAt: time.Now().UnixMilli()}
		_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_refunds(id,tenant_id,idempotency_key,payment_id,amount_paise,hold_id,state,created_at) VALUES(?,?,?,?,?,?,'unknown',?)"), out.ID, tenant, key, payment, paise, hold.ID, out.CreatedAt)
		return err
	})
	return out, err
}

func (engine *Engine) GetRefund(ctx context.Context, id string) (Refund, error) {

	return scanRefund(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
}

func (engine *Engine) PendingRefunds(ctx context.Context, limit int) ([]Refund, error) {

	ids, err := engine.claimReconciliation(ctx, "commerce_refunds", "state IN('pending','unknown')", limit)
	if err != nil {
		return nil, err
	}
	out := make([]Refund, 0, len(ids))
	for _, id := range ids {
		refund, err := scanRefund(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
		if err != nil {
			return nil, err
		}
		out = append(out, refund)
	}
	return out, nil
}
