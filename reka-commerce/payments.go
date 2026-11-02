package commerce

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func scanCheckout(row interface{ Scan(...any) error }) (Checkout, error) {
	var c Checkout
	err := row.Scan(&c.ID, &c.TenantID, &c.AmountPaise, &c.Currency, &c.Environment, &c.OrderID, &c.PaymentID, &c.State, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return c, err
}

const checkoutCols = "id,tenant_id,amount_paise,currency,environment,COALESCE(order_id,''),COALESCE(payment_id,''),state,created_at"

func (e *Engine) CreateCheckout(ctx context.Context, tenant, key string, amount int64) (Checkout, error) {

	var result Checkout
	if key == "" || len(key) > 200 || amount < e.cfg.MinTopupPaise || amount > e.cfg.MaxTopupPaise {
		return result, errors.New("invalid top-up amount or idempotency key")
	}
	err := e.withTx(ctx, func(tx *sql.Tx) error {
		b, err := e.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if b.Suspended {
			return ErrSuspended
		}
		existing, err := scanCheckout(tx.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND idempotency_key=?"), tenant, key))
		if err == nil {
			if existing.AmountPaise != amount || existing.Environment != e.cfg.Environment {
				return ErrConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var unresolved int
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT COUNT(*) FROM commerce_checkouts WHERE tenant_id=? AND state='creation_unknown'"), tenant).Scan(&unresolved); err != nil {
			return err
		}
		if unresolved > 0 {
			return ErrUnknownCall
		}
		result = Checkout{ID: uid(), TenantID: tenant, AmountPaise: amount, Currency: "INR", Environment: e.cfg.Environment, State: "created", CreatedAt: time.Now().UnixMilli()}
		_, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_checkouts(id,tenant_id,idempotency_key,amount_paise,currency,environment,state,created_at) VALUES(?,?,?,?,'INR',?,'creation_unknown',?)"), result.ID, tenant, key, amount, e.cfg.Environment, result.CreatedAt)
		return err
	})
	return result, err
}
func (e *Engine) GetCheckout(ctx context.Context, tenant, id string) (Checkout, error) {

	return scanCheckout(e.db.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND id=?"), tenant, id))
}

// BindVerification records the mutation identity after checkout signature
// verification. Capture uniqueness alone cannot detect a reused API request key.
func (e *Engine) BindVerification(ctx context.Context, tenant, key, checkoutID, paymentID string) error {

	if key == "" || len(key) > 200 || checkoutID == "" || paymentID == "" || len(paymentID) > 200 {
		return errors.New("verification identity required")
	}
	return e.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := e.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		if _, err := scanCheckout(tx.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND id=?"), tenant, checkoutID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_verifications(tenant_id,idempotency_key,checkout_id,payment_id,created_at) VALUES(?,?,?,?,?) ON CONFLICT(tenant_id,idempotency_key) DO NOTHING"), tenant, key, checkoutID, paymentID, time.Now().UnixMilli()); err != nil {
			return err
		}
		var previousCheckout, previousPayment string
		if err := tx.QueryRowContext(ctx, e.Bind("SELECT checkout_id,payment_id FROM commerce_verifications WHERE tenant_id=? AND idempotency_key=?"), tenant, key).Scan(&previousCheckout, &previousPayment); err != nil {
			return err
		}
		if previousCheckout != checkoutID || previousPayment != paymentID {
			return ErrConflict
		}
		return nil
	})
}
func (e *Engine) CheckoutByOrder(ctx context.Context, id string) (Checkout, error) {

	return scanCheckout(e.db.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE order_id=?"), id))
}
func (e *Engine) AttachOrder(ctx context.Context, tenant, id, order string) (Checkout, error) {

	var c Checkout
	if strings.TrimSpace(order) == "" {
		return c, errors.New("order id required")
	}
	err := e.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := e.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		var err error
		c, err = scanCheckout(tx.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND id=?"), tenant, id))
		if err != nil {
			return err
		}
		if c.OrderID != "" && c.OrderID != order {
			return ErrConflict
		}
		if c.State == "captured" {
			return nil
		}
		_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_checkouts SET order_id=?,state='order_created' WHERE id=?"), order, id)
		c.OrderID = order
		c.State = "order_created"
		return err
	})
	return c, err
}
func (e *Engine) Capture(ctx context.Context, c Capture) (Checkout, error) {

	var result Checkout
	if c.PaymentID == "" || c.OrderID == "" || c.Currency != "INR" || c.Environment != e.cfg.Environment {
		return result, ErrConflict
	}
	err := e.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = scanCheckout(tx.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE id=?"), c.CheckoutID))
		if err != nil {
			return err
		}
		if _, err = e.lockAccount(ctx, tx, result.TenantID); err != nil {
			return err
		}
		result, err = scanCheckout(tx.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE id=?"), c.CheckoutID))
		if err != nil {
			return err
		}
		if result.OrderID != c.OrderID || result.AmountPaise != c.AmountPaise || result.Currency != c.Currency || result.Environment != c.Environment {
			return ErrConflict
		}
		if result.State == "captured" {
			if result.PaymentID != c.PaymentID {
				return ErrConflict
			}
			return nil
		}
		amount, err := safeMul(c.AmountPaise, UnitsPerPaise)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_checkouts SET payment_id=?,state='captured' WHERE id=?"), c.PaymentID, c.CheckoutID)
		if err != nil {
			return err
		}
		posted, err := e.post(ctx, tx, result.TenantID, "capture:"+e.cfg.Environment+":"+c.PaymentID, "capture", c.PaymentID, "verified captured payment", amount, true)
		if err != nil {
			return err
		}
		if posted {
			if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_funding_lots(id,tenant_id,payment_id,remaining_units,created_at) VALUES(?,?,?,?,?)"), uid(), result.TenantID, c.PaymentID, amount, time.Now().UnixMilli()); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_receipts(id,tenant_id,payment_id,amount_paise,currency,merchant_name,merchant_status,created_at) VALUES(?,?,?,?,'INR',?,?,?)"), uid(), result.TenantID, c.PaymentID, c.AmountPaise, e.cfg.MerchantName, e.cfg.MerchantStatus, time.Now().UnixMilli()); err != nil {
				return err
			}
		}
		result.PaymentID = c.PaymentID
		result.State = "captured"
		return nil
	})
	return result, err
}
func (e *Engine) PendingCheckouts(ctx context.Context, limit int) ([]Checkout, error) {

	ids, err := e.claimReconciliation(ctx, "commerce_checkouts", "state<>'captured'", limit)
	if err != nil {
		return nil, err
	}
	out := make([]Checkout, 0, len(ids))
	for _, id := range ids {
		c, err := scanCheckout(e.db.QueryRowContext(ctx, e.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE id=?"), id))
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
func (e *Engine) ListPayments(ctx context.Context, tenant string, p Page) ([]Checkout, error) {

	limit, before := page(p)
	q := "SELECT " + checkoutCols + " FROM commerce_checkouts WHERE tenant_id=?"
	args := []any{tenant}
	if before != "" {
		q += " AND (created_at,id)<(SELECT created_at,id FROM commerce_checkouts WHERE id=? AND tenant_id=?)"
		args = append(args, before, tenant)
	}
	q += " ORDER BY created_at DESC,id DESC LIMIT ?"
	args = append(args, limit)
	return e.checkouts(ctx, q, args...)
}
func (e *Engine) checkouts(ctx context.Context, q string, args ...any) ([]Checkout, error) {
	rows, err := e.db.QueryContext(ctx, e.Bind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Checkout{}
	for rows.Next() {
		c, err := scanCheckout(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
func (e *Engine) ListReceipts(ctx context.Context, tenant string, p Page) ([]Receipt, error) {

	limit, before := page(p)
	q := "SELECT id,payment_id,amount_paise,currency,merchant_name,merchant_status,created_at FROM commerce_receipts WHERE tenant_id=?"
	args := []any{tenant}
	if before != "" {
		q += " AND (created_at,id)<(SELECT created_at,id FROM commerce_receipts WHERE id=? AND tenant_id=?)"
		args = append(args, before, tenant)
	}
	q += " ORDER BY created_at DESC,id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := e.db.QueryContext(ctx, e.Bind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Receipt{}
	for rows.Next() {
		var r Receipt
		if err = rows.Scan(&r.ID, &r.PaymentID, &r.AmountPaise, &r.Currency, &r.MerchantName, &r.MerchantStatus, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const refundCols = "id,tenant_id,payment_id,amount_paise,COALESCE(gateway_refund_id,''),state,created_at"

func scanRefund(row interface{ Scan(...any) error }) (Refund, error) {
	var r Refund
	err := row.Scan(&r.ID, &r.TenantID, &r.PaymentID, &r.AmountPaise, &r.GatewayRefundID, &r.State, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return r, err
}
func (e *Engine) PrepareRefund(ctx context.Context, tenant, key, payment string, paise int64) (Refund, error) {

	var out Refund
	if key == "" || payment == "" || paise <= 0 {
		return out, errors.New("invalid refund")
	}
	amount, err := safeMul(paise, UnitsPerPaise)
	if err != nil {
		return out, err
	}
	err = e.withTx(ctx, func(tx *sql.Tx) error {
		b, err := e.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if b.Suspended {
			return ErrSuspended
		}
		out, err = scanRefund(tx.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE tenant_id=? AND idempotency_key=?"), tenant, key))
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
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT COUNT(*) FROM commerce_refunds WHERE payment_id=? AND state IN('pending','unknown')"), payment).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		var paid, refunded, disputed int64
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT amount_paise FROM commerce_checkouts WHERE payment_id=? AND tenant_id=? AND state='captured' AND environment=?"), payment, tenant, e.cfg.Environment).Scan(&paid); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT COALESCE(SUM(amount_paise),0) FROM commerce_refunds WHERE payment_id=? AND state<>'failed'"), payment).Scan(&refunded); err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT COALESCE(SUM(amount_paise),0) FROM commerce_disputes WHERE payment_id=? AND state='lost'"), payment).Scan(&disputed); err != nil {
			return err
		}
		if refunded > paid || disputed > paid-refunded || paise > paid-refunded-disputed {
			return ErrBillingRequired
		}
		h, err := e.createHold(ctx, tx, b, "refund:"+key, "refund", amount, "", payment)
		if err != nil {
			return err
		}
		out = Refund{ID: uid(), TenantID: tenant, PaymentID: payment, AmountPaise: paise, State: "unknown", CreatedAt: time.Now().UnixMilli()}
		_, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_refunds(id,tenant_id,idempotency_key,payment_id,amount_paise,hold_id,state,created_at) VALUES(?,?,?,?,?,?,'unknown',?)"), out.ID, tenant, key, payment, paise, h.ID, out.CreatedAt)
		return err
	})
	return out, err
}
func (e *Engine) GetRefund(ctx context.Context, id string) (Refund, error) {

	return scanRefund(e.db.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
}
func (e *Engine) CompleteRefund(ctx context.Context, id, gatewayID, state string) (Refund, error) {

	var out Refund
	if state != "pending" && state != "processed" && state != "failed" && state != "unknown" {
		return out, errors.New("invalid refund state")
	}
	err := e.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = scanRefund(tx.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
		if err != nil {
			return err
		}
		if _, err = e.lockAccount(ctx, tx, out.TenantID); err != nil {
			return err
		}
		out, err = scanRefund(tx.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
		if err != nil {
			return err
		}
		if out.GatewayRefundID != "" && gatewayID != "" && out.GatewayRefundID != gatewayID {
			return ErrConflict
		}
		if out.State == "processed" || out.State == "failed" {
			// Delivery can race API reconciliation. An older nonterminal event
			// cannot reverse a definitive refund outcome or release its hold twice.
			if state == "pending" || state == "unknown" {
				return nil
			}
			if out.State != state {
				return ErrConflict
			}
			return nil
		}
		if gatewayID == "" {
			gatewayID = out.GatewayRefundID
		}
		if state == "processed" && gatewayID == "" {
			return errors.New("processed refund requires gateway id")
		}
		var holdID string
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT hold_id FROM commerce_refunds WHERE id=?"), id).Scan(&holdID); err != nil {
			return err
		}
		if holdID == "" {
			// Gateway-dashboard refunds have no customer hold. The account was
			// frozen on ingestion; verified cash reversal is accounted explicitly.
			if state == "processed" {
				if err = e.reverseExternalRefund(ctx, tx, out); err != nil {
					return err
				}
			}
		} else if state == "processed" || state == "failed" {
			h, err := e.hold(ctx, tx, out.TenantID, holdID)
			if err != nil {
				return err
			}
			charge := int64(0)
			if state == "processed" {
				charge = h.AmountUnits
			}
			if err = e.consumeHold(ctx, tx, h, charge); err != nil {
				return err
			}
			if charge > 0 {
				if _, err = e.post(ctx, tx, out.TenantID, "refund:"+id, "refund", gatewayID, "verified refund", charge, false); err != nil {
					return err
				}
			}
		}
		var gateway any
		if gatewayID != "" {
			gateway = gatewayID
		}
		_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_refunds SET gateway_refund_id=?,state=? WHERE id=?"), gateway, state, id)
		out.GatewayRefundID = gatewayID
		out.State = state
		return err
	})
	return out, err
}
func (e *Engine) PendingRefunds(ctx context.Context, limit int) ([]Refund, error) {

	ids, err := e.claimReconciliation(ctx, "commerce_refunds", "state IN('pending','unknown')", limit)
	if err != nil {
		return nil, err
	}
	out := make([]Refund, 0, len(ids))
	for _, id := range ids {
		r, err := scanRefund(e.db.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
func (e *Engine) ApplyGatewayRefund(ctx context.Context, gatewayID, paymentID string, amountPaise int64, state string) error {

	if gatewayID == "" || paymentID == "" || amountPaise <= 0 || (state != "unknown" && state != "pending" && state != "processed" && state != "failed") {
		return errors.New("invalid gateway refund")
	}
	r, err := scanRefund(e.db.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE gateway_refund_id=?"), gatewayID))
	if errors.Is(err, ErrNotFound) {
		r, err = scanRefund(e.db.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE payment_id=? AND amount_paise=? AND state IN('pending','unknown')"), paymentID, amountPaise))
	}
	if errors.Is(err, ErrNotFound) {
		r, err = e.ingestExternalRefund(ctx, gatewayID, paymentID, amountPaise)
	}
	if err != nil {
		return err
	}
	if r.PaymentID != paymentID || r.AmountPaise != amountPaise {
		return ErrConflict
	}
	_, err = e.CompleteRefund(ctx, r.ID, gatewayID, state)
	return err
}

func (e *Engine) ingestExternalRefund(ctx context.Context, gatewayID, paymentID string, paise int64) (Refund, error) {
	var out Refund
	var tenant string
	var paid int64
	err := e.db.QueryRowContext(ctx, e.Bind("SELECT tenant_id,amount_paise FROM commerce_checkouts WHERE payment_id=? AND state='captured' AND environment=?"), paymentID, e.cfg.Environment).Scan(&tenant, &paid)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if paise > paid {
		return out, ErrConflict
	}
	err = e.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := e.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		out, err = scanRefund(tx.QueryRowContext(ctx, e.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE gateway_refund_id=?"), gatewayID))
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
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_refunds(id,tenant_id,idempotency_key,payment_id,amount_paise,hold_id,gateway_refund_id,state,created_at) VALUES(?,?,?,?,?,'',?,'unknown',?)"), out.ID, tenant, "external:"+gatewayID, paymentID, paise, gatewayID, out.CreatedAt); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET suspended=1 WHERE tenant_id=?"), tenant); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_audit(id,tenant_id,action,reason,created_at) VALUES(?,?,?,?,?)"), "external-refund:"+gatewayID, tenant, "untracked_gateway_refund", paymentID, time.Now().UnixMilli())
		return err
	})
	return out, err
}

func (e *Engine) reverseExternalRefund(ctx context.Context, tx *sql.Tx, r Refund) error {
	amount, err := safeMul(r.AmountPaise, UnitsPerPaise)
	if err != nil {
		return err
	}
	b, err := e.lockAccount(ctx, tx, r.TenantID)
	if err != nil {
		return err
	}
	var available int64
	if err = tx.QueryRowContext(ctx, e.Bind("SELECT COALESCE(SUM(remaining_units-reserved_units),0) FROM commerce_funding_lots WHERE tenant_id=? AND payment_id=?"), r.TenantID, r.PaymentID).Scan(&available); err != nil {
		return err
	}
	reversed := min(available, amount)
	if reversed > 0 {
		h, err := e.createHold(ctx, tx, b, "external-refund:"+r.ID, "external_refund", reversed, "", r.PaymentID)
		if err != nil {
			return err
		}
		if err = e.consumeHold(ctx, tx, h, reversed); err != nil {
			return err
		}
	}
	journal := uid()
	if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_journal(id,event_key,tenant_id,kind,amount_units,reference,reason,created_at) VALUES(?,?,?,'external_refund',?,?,?,?)"), journal, "external-refund:"+r.ID, r.TenantID, amount, r.GatewayRefundID, "verified external refund", time.Now().UnixMilli()); err != nil {
		return err
	}
	if reversed > 0 {
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journal, "customer:"+r.TenantID, -reversed); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET balance_units=balance_units-? WHERE tenant_id=?"), reversed, r.TenantID); err != nil {
			return err
		}
	}
	if loss := amount - reversed; loss > 0 {
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journal, "platform:external_refund_loss", -loss); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journal, "platform:gateway_refund", amount)
	return err
}
func (e *Engine) ApplyDispute(ctx context.Context, disputeID, paymentID string, amountPaise int64, state string) error {

	if disputeID == "" || paymentID == "" || amountPaise <= 0 {
		return errors.New("invalid dispute")
	}
	var tenant string
	var paid int64
	if err := e.db.QueryRowContext(ctx, e.Bind("SELECT tenant_id,amount_paise FROM commerce_checkouts WHERE payment_id=? AND state='captured'"), paymentID).Scan(&tenant, &paid); err != nil {
		return err
	}
	if amountPaise > paid {
		return ErrConflict
	}
	state = strings.ToLower(state)
	return e.withTx(ctx, func(tx *sql.Tx) error {
		b, err := e.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		var previousPayment, previousState string
		var previousAmount int64
		err = tx.QueryRowContext(ctx, e.Bind("SELECT payment_id,amount_paise,state FROM commerce_disputes WHERE id=?"), disputeID).Scan(&previousPayment, &previousAmount, &previousState)
		if err == nil {
			if previousPayment != paymentID || previousAmount != amountPaise {
				return ErrConflict
			}
			if previousState == "lost" {
				return nil
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_disputes(id,tenant_id,payment_id,amount_paise,state,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET state=excluded.state"), disputeID, tenant, paymentID, amountPaise, state, time.Now().UnixMilli()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET suspended=1 WHERE tenant_id=?"), tenant); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_audit(id,tenant_id,action,reason,created_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO NOTHING"), "dispute:"+disputeID+":"+state, tenant, "payment_dispute", paymentID+":"+state, time.Now().UnixMilli()); err != nil {
			return err
		}
		if state != "lost" {
			return nil
		}
		amount, err := safeMul(amountPaise, UnitsPerPaise)
		if err != nil {
			return err
		}
		var available int64
		if err = tx.QueryRowContext(ctx, e.Bind("SELECT COALESCE(SUM(remaining_units-reserved_units),0) FROM commerce_funding_lots WHERE tenant_id=? AND payment_id=?"), tenant, paymentID).Scan(&available); err != nil {
			return err
		}
		reversed := min(available, amount)
		if reversed > 0 {
			h, err := e.createHold(ctx, tx, b, "dispute:"+disputeID, "dispute", reversed, "", paymentID)
			if err != nil {
				return err
			}
			if err = e.consumeHold(ctx, tx, h, reversed); err != nil {
				return err
			}
		}
		journalID := uid()
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_journal(id,event_key,tenant_id,kind,amount_units,reference,reason,created_at) VALUES(?,?,?,'dispute',?,?,?,?)"), journalID, "dispute:"+disputeID, tenant, amount, paymentID, "verified lost dispute", time.Now().UnixMilli()); err != nil {
			return err
		}
		if reversed > 0 {
			if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journalID, "customer:"+tenant, -reversed); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET balance_units=balance_units-? WHERE tenant_id=?"), reversed, tenant); err != nil {
				return err
			}
		}
		if loss := amount - reversed; loss > 0 {
			if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journalID, "platform:dispute_loss", -loss); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journalID, "platform:gateway_reversal", amount); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_disputes SET reversed_units=? WHERE id=?"), reversed, disputeID)
		return err
	})
}
func (e *Engine) IngestWebhook(ctx context.Context, id, kind string, body []byte) (bool, error) {

	if id == "" || len(id) > 200 || len(body) > 512*1024 {
		return false, errors.New("invalid webhook envelope")
	}
	r, err := e.db.ExecContext(ctx, e.Bind("INSERT INTO commerce_webhooks(id,kind,body,state,created_at) VALUES(?,?,?,'pending',?) ON CONFLICT(id) DO NOTHING"), id, kind, body, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}
func (e *Engine) PendingWebhooks(ctx context.Context, limit int) ([]Webhook, error) {

	ids, err := e.claimReconciliation(ctx, "commerce_webhooks", "state='pending'", limit)
	if err != nil {
		return nil, err
	}
	result := make([]Webhook, 0, len(ids))
	for _, id := range ids {
		var w Webhook
		if err = e.db.QueryRowContext(ctx, e.Bind("SELECT id,kind,body,created_at FROM commerce_webhooks WHERE id=?"), id).Scan(&w.ID, &w.Kind, &w.Body, &w.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, w)
	}
	return result, nil
}

// claimReconciliation rotates a bounded batch durably, so an unpaid order or
// poison event cannot monopolize every replica's reconciliation loop. The
// financial operations remain independently idempotent if a batch outlives its lease.
func (e *Engine) claimReconciliation(ctx context.Context, table, predicate string, limit int) ([]string, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	ids := []string{}
	err := e.withTx(ctx, func(tx *sql.Tx) error {
		now := time.Now()
		q := "SELECT id FROM " + table + " WHERE " + predicate + " AND next_attempt<=? ORDER BY next_attempt,created_at,id LIMIT ? FOR UPDATE SKIP LOCKED"
		rows, err := tx.QueryContext(ctx, e.Bind(q), now.UnixMilli(), limit)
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
			if _, err = tx.ExecContext(ctx, e.Bind("UPDATE "+table+" SET next_attempt=? WHERE id=?"), now.Add(time.Minute).UnixMilli(), id); err != nil {
				return err
			}
		}
		return nil
	})
	return ids, err
}

// ReconciliationOutstanding checks durable uncertainty without claiming work or
// hiding records beyond a reconciler's current batch.
func (e *Engine) ReconciliationOutstanding(ctx context.Context) (unresolvedOrders, unknownRefunds, pendingEvents int64, err error) {

	err = e.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM commerce_checkouts WHERE COALESCE(order_id,'')=''),
		(SELECT COUNT(*) FROM commerce_refunds WHERE state='unknown'),
		(SELECT COUNT(*) FROM commerce_webhooks WHERE state='pending')`).Scan(&unresolvedOrders, &unknownRefunds, &pendingEvents)
	return
}
func (e *Engine) CompleteWebhook(ctx context.Context, id string) error {

	_, err := e.db.ExecContext(ctx, e.Bind("UPDATE commerce_webhooks SET state='done',completed_at=? WHERE id=?"), time.Now().UnixMilli(), id)
	return err
}
