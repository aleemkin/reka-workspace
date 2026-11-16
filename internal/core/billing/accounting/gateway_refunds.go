package accounting

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/money"
)

func (engine *Engine) ApplyGatewayRefund(ctx context.Context, gatewayID, paymentID string, amountPaise int64, state string) error {

	if gatewayID == "" || paymentID == "" || amountPaise <= 0 || (state != "unknown" && state != "pending" && state != "processed" && state != "failed") {
		return errors.New("invalid gateway refund")
	}
	refund, err := scanRefund(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE gateway_refund_id=?"), gatewayID))
	if errors.Is(err, ErrNotFound) {
		refund, err = scanRefund(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE payment_id=? AND amount_paise=? AND state IN('pending','unknown')"), paymentID, amountPaise))
	}
	if errors.Is(err, ErrNotFound) {
		refund, err = engine.ingestExternalRefund(ctx, gatewayID, paymentID, amountPaise)
	}
	if err != nil {
		return err
	}
	if refund.PaymentID != paymentID || refund.AmountPaise != amountPaise {
		return ErrConflict
	}
	_, err = engine.CompleteRefund(ctx, refund.ID, gatewayID, state)
	return err
}

func (engine *Engine) ingestExternalRefund(ctx context.Context, gatewayID, paymentID string, paise int64) (Refund, error) {
	var out Refund
	var tenant string
	var paid int64
	err := engine.db.QueryRowContext(ctx, engine.Bind("SELECT tenant_id,amount_paise FROM commerce_checkouts WHERE payment_id=? AND state='captured' AND environment=?"), paymentID, engine.cfg.Environment).Scan(&tenant, &paid)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if paise > paid {
		return out, ErrConflict
	}
	err = engine.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := engine.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		out, err = scanRefund(tx.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE gateway_refund_id=?"), gatewayID))
		if err == nil {
			if out.TenantID != tenant || out.PaymentID != paymentID || out.AmountPaise != paise {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		out = Refund{ID: uid(), TenantID: tenant, PaymentID: paymentID, AmountPaise: paise, GatewayRefundID: gatewayID, State: "unknown", CreatedAt: time.Now().UnixMilli()}
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_refunds(id,tenant_id,idempotency_key,payment_id,amount_paise,hold_id,gateway_refund_id,state,created_at) VALUES(?,?,?,?,?,'',?,'unknown',?)"), out.ID, tenant, "external:"+gatewayID, paymentID, paise, gatewayID, out.CreatedAt); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET suspended=1 WHERE tenant_id=?"), tenant); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_audit(id,tenant_id,action,reason,created_at) VALUES(?,?,?,?,?)"), "external-refund:"+gatewayID, tenant, "untracked_gateway_refund", paymentID, time.Now().UnixMilli())
		return err
	})
	return out, err
}

func (engine *Engine) reverseExternalRefund(ctx context.Context, tx *sql.Tx, refund Refund) error {
	amount, err := money.Multiply(refund.AmountPaise, UnitsPerPaise)
	if err != nil {
		return err
	}
	balance, err := engine.lockAccount(ctx, tx, refund.TenantID)
	if err != nil {
		return err
	}
	var available int64
	if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COALESCE(SUM(remaining_units-reserved_units),0) FROM commerce_funding_lots WHERE tenant_id=? AND payment_id=?"), refund.TenantID, refund.PaymentID).Scan(&available); err != nil {
		return err
	}
	reversed := min(available, amount)
	if reversed > 0 {
		h, err := engine.createHold(ctx, tx, balance, "external-refund:"+refund.ID, "external_refund", reversed, "", refund.PaymentID)
		if err != nil {
			return err
		}
		if err = engine.consumeHold(ctx, tx, h, reversed); err != nil {
			return err
		}
	}
	journal := uid()
	if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_journal(id,event_key,tenant_id,kind,amount_units,reference,reason,created_at) VALUES(?,?,?,'external_refund',?,?,?,?)"), journal, "external-refund:"+refund.ID, refund.TenantID, amount, refund.GatewayRefundID, "verified external refund", time.Now().UnixMilli()); err != nil {
		return err
	}
	if reversed > 0 {
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journal, "customer:"+refund.TenantID, -reversed); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET balance_units=balance_units-? WHERE tenant_id=?"), reversed, refund.TenantID); err != nil {
			return err
		}
	}
	if loss := amount - reversed; loss > 0 {
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journal, "platform:external_refund_loss", -loss); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journal, "platform:gateway_refund", amount)
	return err
}
