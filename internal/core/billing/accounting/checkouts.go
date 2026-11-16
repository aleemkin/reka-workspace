package accounting

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/money"
)

func scanCheckout(row interface{ Scan(...any) error }) (Checkout, error) {
	var checkout Checkout
	err := row.Scan(&checkout.ID, &checkout.TenantID, &checkout.AmountPaise, &checkout.Currency, &checkout.Environment, &checkout.OrderID, &checkout.PaymentID, &checkout.State, &checkout.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return checkout, err
}

const checkoutCols = "id,tenant_id,amount_paise,currency,environment,COALESCE(order_id,''),COALESCE(payment_id,''),state,created_at"

func (engine *Engine) CreateCheckout(ctx context.Context, tenant, key string, amount int64) (Checkout, error) {

	var result Checkout
	if key == "" || len(key) > 200 || amount < engine.cfg.MinTopupPaise || amount > engine.cfg.MaxTopupPaise {
		return result, errors.New("invalid top-up amount or idempotency key")
	}
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		b, err := engine.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if b.Suspended {
			return ErrSuspended
		}
		existing, err := scanCheckout(tx.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND idempotency_key=?"), tenant, key))
		if err == nil {
			if existing.AmountPaise != amount || existing.Environment != engine.cfg.Environment {
				return ErrConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var unresolved int
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COUNT(*) FROM commerce_checkouts WHERE tenant_id=? AND state='creation_unknown'"), tenant).Scan(&unresolved); err != nil {
			return err
		}
		if unresolved > 0 {
			return ErrUnknownCall
		}
		result = Checkout{ID: uid(), TenantID: tenant, AmountPaise: amount, Currency: "INR", Environment: engine.cfg.Environment, State: "created", CreatedAt: time.Now().UnixMilli()}
		_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_checkouts(id,tenant_id,idempotency_key,amount_paise,currency,environment,state,created_at) VALUES(?,?,?,?,'INR',?,'creation_unknown',?)"), result.ID, tenant, key, amount, engine.cfg.Environment, result.CreatedAt)
		return err
	})
	return result, err
}

func (engine *Engine) GetCheckout(ctx context.Context, tenant, id string) (Checkout, error) {

	return scanCheckout(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND id=?"), tenant, id))
}

// BindVerification records the mutation identity after checkout signature
// verification. Capture uniqueness alone cannot detect a reused API request key.
func (engine *Engine) BindVerification(ctx context.Context, tenant, key, checkoutID, paymentID string) error {

	if key == "" || len(key) > 200 || checkoutID == "" || paymentID == "" || len(paymentID) > 200 {
		return errors.New("verification identity required")
	}
	return engine.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := engine.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		if _, err := scanCheckout(tx.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND id=?"), tenant, checkoutID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_verifications(tenant_id,idempotency_key,checkout_id,payment_id,created_at) VALUES(?,?,?,?,?) ON CONFLICT(tenant_id,idempotency_key) DO NOTHING"), tenant, key, checkoutID, paymentID, time.Now().UnixMilli()); err != nil {
			return err
		}
		var previousCheckout, previousPayment string
		if err := tx.QueryRowContext(ctx, engine.Bind("SELECT checkout_id,payment_id FROM commerce_verifications WHERE tenant_id=? AND idempotency_key=?"), tenant, key).Scan(&previousCheckout, &previousPayment); err != nil {
			return err
		}
		if previousCheckout != checkoutID || previousPayment != paymentID {
			return ErrConflict
		}
		return nil
	})
}

func (engine *Engine) CheckoutByOrder(ctx context.Context, id string) (Checkout, error) {

	return scanCheckout(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE order_id=?"), id))
}

func (engine *Engine) AttachOrder(ctx context.Context, tenant, id, order string) (Checkout, error) {

	var checkout Checkout
	if strings.TrimSpace(order) == "" {
		return checkout, errors.New("order id required")
	}
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := engine.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		var err error
		checkout, err = scanCheckout(tx.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE tenant_id=? AND id=?"), tenant, id))
		if err != nil {
			return err
		}
		if checkout.OrderID != "" && checkout.OrderID != order {
			return ErrConflict
		}
		if checkout.State == "captured" {
			return nil
		}
		_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_checkouts SET order_id=?,state='order_created' WHERE id=?"), order, id)
		checkout.OrderID = order
		checkout.State = "order_created"
		return err
	})
	return checkout, err
}

func (engine *Engine) Capture(ctx context.Context, capture Capture) (Checkout, error) {

	var result Checkout
	if capture.PaymentID == "" || capture.OrderID == "" || capture.Currency != "INR" || capture.Environment != engine.cfg.Environment {
		return result, ErrConflict
	}
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = scanCheckout(tx.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE id=?"), capture.CheckoutID))
		if err != nil {
			return err
		}
		if _, err = engine.lockAccount(ctx, tx, result.TenantID); err != nil {
			return err
		}
		result, err = scanCheckout(tx.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE id=?"), capture.CheckoutID))
		if err != nil {
			return err
		}
		if result.OrderID != capture.OrderID || result.AmountPaise != capture.AmountPaise || result.Currency != capture.Currency || result.Environment != capture.Environment {
			return ErrConflict
		}
		if result.State == "captured" {
			if result.PaymentID != capture.PaymentID {
				return ErrConflict
			}
			return nil
		}
		amount, err := money.Multiply(capture.AmountPaise, UnitsPerPaise)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_checkouts SET payment_id=?,state='captured' WHERE id=?"), capture.PaymentID, capture.CheckoutID)
		if err != nil {
			return err
		}
		posted, err := engine.post(ctx, tx, result.TenantID, "capture:"+engine.cfg.Environment+":"+capture.PaymentID, "capture", capture.PaymentID, "verified captured payment", amount, true)
		if err != nil {
			return err
		}
		if posted {
			if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_funding_lots(id,tenant_id,payment_id,remaining_units,created_at) VALUES(?,?,?,?,?)"), uid(), result.TenantID, capture.PaymentID, amount, time.Now().UnixMilli()); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_receipts(id,tenant_id,payment_id,amount_paise,currency,merchant_name,merchant_status,created_at) VALUES(?,?,?,?,'INR',?,?,?)"), uid(), result.TenantID, capture.PaymentID, capture.AmountPaise, engine.cfg.MerchantName, engine.cfg.MerchantStatus, time.Now().UnixMilli()); err != nil {
				return err
			}
		}
		result.PaymentID = capture.PaymentID
		result.State = "captured"
		return nil
	})
	return result, err
}

func (engine *Engine) PendingCheckouts(ctx context.Context, limit int) ([]Checkout, error) {

	ids, err := engine.claimReconciliation(ctx, "commerce_checkouts", "state<>'captured'", limit)
	if err != nil {
		return nil, err
	}
	out := make([]Checkout, 0, len(ids))
	for _, id := range ids {
		checkout, err := scanCheckout(engine.db.QueryRowContext(ctx, engine.Bind("SELECT "+checkoutCols+" FROM commerce_checkouts WHERE id=?"), id))
		if err != nil {
			return nil, err
		}
		out = append(out, checkout)
	}
	return out, nil
}

func (engine *Engine) ListPayments(ctx context.Context, tenant string, pagination Page) ([]Checkout, error) {

	limit, before := page(pagination)
	query := "SELECT " + checkoutCols + " FROM commerce_checkouts WHERE tenant_id=?"
	args := []any{tenant}
	if before != "" {
		query += " AND (created_at,id)<(SELECT created_at,id FROM commerce_checkouts WHERE id=? AND tenant_id=?)"
		args = append(args, before, tenant)
	}
	query += " ORDER BY created_at DESC,id DESC LIMIT ?"
	args = append(args, limit)
	return engine.checkouts(ctx, query, args...)
}

func (engine *Engine) checkouts(ctx context.Context, query string, args ...any) ([]Checkout, error) {
	rows, err := engine.db.QueryContext(ctx, engine.Bind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Checkout{}
	for rows.Next() {
		checkout, err := scanCheckout(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, checkout)
	}
	return result, rows.Err()
}
