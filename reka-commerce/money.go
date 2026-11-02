package commerce

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
)

func (e *Engine) post(ctx context.Context, tx *sql.Tx, tenant, event, kind, reference, reason string, amount int64, credit bool) (bool, error) {
	if amount <= 0 {
		return false, errors.New("journal amount must be positive")
	}
	id := uid()
	res, err := tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_journal(id,event_key,tenant_id,kind,amount_units,reference,reason,created_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(event_key) DO NOTHING"), id, event, tenant, kind, amount, reference, reason, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	signed := amount
	if !credit {
		signed = -amount
	}
	if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?),(?,?,?)"), id, "customer:"+tenant, signed, id, "platform:"+kind, -signed); err != nil {
		return false, err
	}
	var balance int64
	if err = tx.QueryRowContext(ctx, e.Bind("SELECT balance_units FROM commerce_accounts WHERE tenant_id=?"), tenant).Scan(&balance); err != nil {
		return false, err
	}
	balance, err = safeAdd(balance, signed)
	if err != nil || balance < 0 {
		return false, ErrBillingRequired
	}
	if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET balance_units=? WHERE tenant_id=?"), balance, tenant); err != nil {
		return false, err
	}
	return true, nil
}

// Adjust is an audited compensating entry; positive adjustments are never refundable funding.
func (e *Engine) Adjust(ctx context.Context, tenant, idempotencyKey string, amountUnits int64, reason string) error {

	if idempotencyKey == "" || reason == "" || amountUnits == 0 || amountUnits == math.MinInt64 {
		return errors.New("idempotency key, nonzero amount and reason required")
	}
	return e.withTx(ctx, func(tx *sql.Tx) error {
		b, err := e.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		var prevAmount int64
		var prevReason, kind string
		err = tx.QueryRowContext(ctx, e.Bind("SELECT amount_units,reason,kind FROM commerce_journal WHERE event_key=?"), "adjust:"+tenant+":"+idempotencyKey).Scan(&prevAmount, &prevReason, &kind)
		if err == nil {
			expected := amountUnits
			if expected < 0 {
				expected = -expected
			}
			if prevAmount != expected || prevReason != reason || (amountUnits > 0) != (kind == "adjust_credit") {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		credit := amountUnits > 0
		amount := amountUnits
		kind = "adjust_credit"
		if !credit {
			amount = -amount
			kind = "adjust_debit"
			if b.AvailableUnits < amount {
				return ErrBillingRequired
			}
			h, err := e.createHold(ctx, tx, b, "adjust:"+idempotencyKey, "adjustment", amount, "", "")
			if err != nil {
				return err
			}
			if err = e.consumeHold(ctx, tx, h, amount); err != nil {
				return err
			}
		}
		posted, err := e.post(ctx, tx, tenant, "adjust:"+tenant+":"+idempotencyKey, kind, "", reason, amount, credit)
		if err != nil {
			return err
		}
		if posted && credit {
			_, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_funding_lots(id,tenant_id,payment_id,remaining_units,created_at) VALUES(?,?,'',?,?)"), uid(), tenant, amount, time.Now().UnixMilli())
		}
		return err
	})
}

func (e *Engine) ReserveHold(ctx context.Context, tenant, logicalID, model, tariff string) (Hold, error) {

	var h Hold
	err := e.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		h, err = e.ReserveHoldTx(ctx, tx, tenant, logicalID, model, tariff)
		return err
	})
	return h, err
}
func (e *Engine) ReserveHoldTx(ctx context.Context, tx *sql.Tx, tenant, logicalID, model, tariff string) (Hold, error) {

	b, err := e.lockAccount(ctx, tx, tenant)
	if err != nil {
		return Hold{}, err
	}
	if err = e.admission(ctx, tx, b); err != nil {
		return Hold{}, err
	}
	amount := int64(0)
	if e.cfg.Mode == ModeEnforced {
		r, err := e.rate(ctx, tx, tariff, model)
		if err != nil {
			return Hold{}, err
		}
		if r.Model != model {
			return Hold{}, ErrConflict
		}
		amount, err = Estimate(r, int64(e.cfg.InputTokenLimit), 4096)
		if err != nil {
			return Hold{}, err
		}
	}
	return e.createHold(ctx, tx, b, logicalID, "audio", amount, "", "")
}
func (e *Engine) createHold(ctx context.Context, tx *sql.Tx, b Balance, logicalID, kind string, amount int64, jobID, paymentID string) (Hold, error) {
	if logicalID == "" || amount < 0 {
		return Hold{}, errors.New("invalid hold")
	}
	var h Hold
	var storedKind string
	err := tx.QueryRowContext(ctx, e.Bind("SELECT id,tenant_id,amount_units,state,job_id,expires_at,kind FROM commerce_holds WHERE tenant_id=? AND logical_id=?"), b.TenantID, logicalID).Scan(&h.ID, &h.TenantID, &h.AmountUnits, &h.State, &h.JobID, &h.ExpiresAt, &storedKind)
	if err == nil {
		if h.AmountUnits != amount || storedKind != kind {
			return Hold{}, ErrConflict
		}
		return h, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return h, err
	}
	if b.AvailableUnits < amount {
		return h, ErrBillingRequired
	}
	h = Hold{ID: uid(), TenantID: b.TenantID, AmountUnits: amount, State: "active", JobID: jobID, ExpiresAt: time.Now().Add(24 * time.Hour).UnixMilli()}
	if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_holds(id,tenant_id,logical_id,kind,amount_units,state,job_id,created_at,expires_at) VALUES(?,?,?,?,?,'active',?,?,?)"), h.ID, h.TenantID, logicalID, kind, amount, jobID, time.Now().UnixMilli(), h.ExpiresAt); err != nil {
		return h, err
	}
	if err = e.allocateLots(ctx, tx, h, paymentID); err != nil {
		return h, err
	}
	_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET reserved_units=reserved_units+? WHERE tenant_id=?"), amount, b.TenantID)
	return h, err
}
func (e *Engine) allocateLots(ctx context.Context, tx *sql.Tx, h Hold, paymentID string) error {
	if h.AmountUnits == 0 {
		return nil
	}
	q := "SELECT id,remaining_units-reserved_units FROM commerce_funding_lots WHERE tenant_id=? AND remaining_units>reserved_units"
	args := []any{h.TenantID}
	if paymentID != "" {
		q += " AND payment_id=?"
		args = append(args, paymentID)
	}
	q += " ORDER BY created_at,id"
	q += " FOR UPDATE"
	rows, err := tx.QueryContext(ctx, e.Bind(q), args...)
	if err != nil {
		return err
	}
	type lot struct {
		id        string
		available int64
	}
	lots := []lot{}
	for rows.Next() {
		var l lot
		if err = rows.Scan(&l.id, &l.available); err != nil {
			rows.Close()
			return err
		}
		lots = append(lots, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	left := h.AmountUnits
	for _, l := range lots {
		n := min(left, l.available)
		if n == 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_hold_lots(hold_id,lot_id,amount_units) VALUES(?,?,?)"), h.ID, l.id, n); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_funding_lots SET reserved_units=reserved_units+? WHERE id=?"), n, l.id); err != nil {
			return err
		}
		left -= n
		if left == 0 {
			break
		}
	}
	if left > 0 {
		return ErrBillingRequired
	}
	return nil
}
func (e *Engine) hold(ctx context.Context, tx *sql.Tx, tenant, id string) (Hold, error) {
	q := "SELECT id,tenant_id,amount_units,state,job_id,expires_at FROM commerce_holds WHERE id=? AND tenant_id=? FOR UPDATE"
	var h Hold
	err := tx.QueryRowContext(ctx, e.Bind(q), id, tenant).Scan(&h.ID, &h.TenantID, &h.AmountUnits, &h.State, &h.JobID, &h.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return h, err
}
func (e *Engine) ReleaseHold(ctx context.Context, tenant, id string) error {

	return e.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := e.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		h, err := e.hold(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if h.State != "active" || h.JobID != "" {
			return nil
		}
		return e.consumeHold(ctx, tx, h, 0)
	})
}

// consumeHold releases all reservations and consumes exactly the charged amount from oldest funding lots.
func (e *Engine) consumeHold(ctx context.Context, tx *sql.Tx, h Hold, charge int64) error {
	if h.State != "active" {
		return ErrConflict
	}
	if charge < 0 || charge > h.AmountUnits {
		return errors.New("charge exceeds admitted amount")
	}
	rows, err := tx.QueryContext(ctx, e.Bind("SELECT l.id,a.amount_units FROM commerce_hold_lots a JOIN commerce_funding_lots l ON l.id=a.lot_id WHERE a.hold_id=? ORDER BY l.created_at,l.id"), h.ID)
	if err != nil {
		return err
	}
	type lot struct {
		id     string
		amount int64
	}
	lots := []lot{}
	for rows.Next() {
		var l lot
		if err = rows.Scan(&l.id, &l.amount); err != nil {
			rows.Close()
			return err
		}
		lots = append(lots, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	left := charge
	for _, l := range lots {
		n := min(left, l.amount)
		if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_funding_lots SET remaining_units=remaining_units-?,reserved_units=reserved_units-? WHERE id=?"), n, l.amount, l.id); err != nil {
			return err
		}
		left -= n
	}
	if left != 0 {
		return fmt.Errorf("funding lot mismatch: %w", ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_accounts SET reserved_units=reserved_units-? WHERE tenant_id=?"), h.AmountUnits, h.TenantID); err != nil {
		return err
	}
	state := "released"
	if charge > 0 {
		state = "consumed"
	}
	_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_holds SET state=? WHERE id=? AND state='active'"), state, h.ID)
	return err
}
