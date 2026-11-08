package accounting

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/aleemkin/reka/internal/commerce/money"
	"github.com/aleemkin/reka/internal/commerce/pricing"
)

func (engine *Engine) post(ctx context.Context, tx *sql.Tx, tenant, event, kind, reference, reason string, amount int64, credit bool) (bool, error) {
	if amount <= 0 {
		return false, errors.New("journal amount must be positive")
	}
	id := uid()
	result, err := tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_journal(id,event_key,tenant_id,kind,amount_units,reference,reason,created_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(event_key) DO NOTHING"), id, event, tenant, kind, amount, reference, reason, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	insertedRows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if insertedRows == 0 {
		return false, nil
	}
	signed := amount
	if !credit {
		signed = -amount
	}
	if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?),(?,?,?)"), id, "customer:"+tenant, signed, id, "platform:"+kind, -signed); err != nil {
		return false, err
	}
	var balance int64
	if err = tx.QueryRowContext(ctx, engine.Bind("SELECT balance_units FROM commerce_accounts WHERE tenant_id=?"), tenant).Scan(&balance); err != nil {
		return false, err
	}
	balance, err = money.Add(balance, signed)
	if err != nil || balance < 0 {
		return false, ErrBillingRequired
	}
	if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET balance_units=? WHERE tenant_id=?"), balance, tenant); err != nil {
		return false, err
	}
	return true, nil
}

// Adjust is an audited compensating entry; positive adjustments are never refundable funding.
func (engine *Engine) Adjust(ctx context.Context, tenant, idempotencyKey string, amountUnits int64, reason string) error {

	if idempotencyKey == "" || reason == "" || amountUnits == 0 || amountUnits == math.MinInt64 {
		return errors.New("idempotency key, nonzero amount and reason required")
	}
	return engine.withTx(ctx, func(tx *sql.Tx) error {
		balance, err := engine.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		var prevAmount int64
		var prevReason, kind string
		err = tx.QueryRowContext(ctx, engine.Bind("SELECT amount_units,reason,kind FROM commerce_journal WHERE event_key=?"), "adjust:"+tenant+":"+idempotencyKey).Scan(&prevAmount, &prevReason, &kind)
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
			if balance.AvailableUnits < amount {
				return ErrBillingRequired
			}
			hold, err := engine.createHold(ctx, tx, balance, "adjust:"+idempotencyKey, "adjustment", amount, "", "")
			if err != nil {
				return err
			}
			if err = engine.consumeHold(ctx, tx, hold, amount); err != nil {
				return err
			}
		}
		posted, err := engine.post(ctx, tx, tenant, "adjust:"+tenant+":"+idempotencyKey, kind, "", reason, amount, credit)
		if err != nil {
			return err
		}
		if posted && credit {
			_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_funding_lots(id,tenant_id,payment_id,remaining_units,created_at) VALUES(?,?,'',?,?)"), uid(), tenant, amount, time.Now().UnixMilli())
		}
		return err
	})
}

// ReserveHold reserves the price of one maximum-size call for queued work.
func (engine *Engine) ReserveHold(ctx context.Context, tenant, logicalID, tariff string) (Hold, error) {

	var hold Hold
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		hold, err = engine.ReserveHoldTx(ctx, tx, tenant, logicalID, tariff)
		return err
	})
	return hold, err
}

// ReserveTaskHold reserves a configured ceiling using the snapshotted tariff.
func (engine *Engine) ReserveTaskHold(ctx context.Context, tenant, logicalID, tariff string, neurons int64) (Hold, error) {
	if neurons == 0 {
		neurons = engine.cfg.MaxCallNeurons
	}
	if neurons < 1 || neurons > engine.cfg.MaxCallNeurons {
		return Hold{}, ErrInputLimit
	}
	var hold Hold
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		hold, err = engine.reserveHoldTx(ctx, tx, tenant, logicalID, tariff, neurons)
		return err
	})
	return hold, err
}

func (engine *Engine) ReserveHoldTx(ctx context.Context, tx *sql.Tx, tenant, logicalID, tariff string) (Hold, error) {
	return engine.reserveHoldTx(ctx, tx, tenant, logicalID, tariff, engine.cfg.MaxCallNeurons)
}

func (engine *Engine) reserveHoldTx(ctx context.Context, tx *sql.Tx, tenant, logicalID, tariff string, neurons int64) (Hold, error) {

	balance, err := engine.lockAccount(ctx, tx, tenant)
	if err != nil {
		return Hold{}, err
	}
	if err = engine.admission(ctx, tx, balance); err != nil {
		return Hold{}, err
	}
	amount := int64(0)
	if engine.cfg.Mode == ModeEnforced {
		rate, err := engine.rate(ctx, tx, tariff)
		if err != nil {
			return Hold{}, err
		}
		amount, err = pricing.Price(rate, neurons)
		if err != nil {
			return Hold{}, err
		}
	}
	return engine.createHold(ctx, tx, balance, logicalID, "audio", amount, "", "")
}
func (engine *Engine) createHold(ctx context.Context, tx *sql.Tx, balance Balance, logicalID, kind string, amount int64, jobID, paymentID string) (Hold, error) {
	if logicalID == "" || amount < 0 {
		return Hold{}, errors.New("invalid hold")
	}
	var hold Hold
	var storedKind string
	err := tx.QueryRowContext(ctx, engine.Bind("SELECT id,tenant_id,amount_units,state,job_id,expires_at,kind FROM commerce_holds WHERE tenant_id=? AND logical_id=?"), balance.TenantID, logicalID).Scan(&hold.ID, &hold.TenantID, &hold.AmountUnits, &hold.State, &hold.JobID, &hold.ExpiresAt, &storedKind)
	if err == nil {
		if hold.AmountUnits != amount || storedKind != kind {
			return Hold{}, ErrConflict
		}
		return hold, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return hold, err
	}
	if balance.AvailableUnits < amount {
		return hold, ErrBillingRequired
	}
	hold = Hold{ID: uid(), TenantID: balance.TenantID, AmountUnits: amount, State: "active", JobID: jobID, ExpiresAt: time.Now().Add(24 * time.Hour).UnixMilli()}
	if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_holds(id,tenant_id,logical_id,kind,amount_units,state,job_id,created_at,expires_at) VALUES(?,?,?,?,?,'active',?,?,?)"), hold.ID, hold.TenantID, logicalID, kind, amount, jobID, time.Now().UnixMilli(), hold.ExpiresAt); err != nil {
		return hold, err
	}
	if err = engine.allocateLots(ctx, tx, hold, paymentID); err != nil {
		return hold, err
	}
	_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET reserved_units=reserved_units+? WHERE tenant_id=?"), amount, balance.TenantID)
	return hold, err
}
func (engine *Engine) allocateLots(ctx context.Context, tx *sql.Tx, hold Hold, paymentID string) error {
	if hold.AmountUnits == 0 {
		return nil
	}
	query := "SELECT id,remaining_units-reserved_units FROM commerce_funding_lots WHERE tenant_id=? AND remaining_units>reserved_units"
	args := []any{hold.TenantID}
	if paymentID != "" {
		query += " AND payment_id=?"
		args = append(args, paymentID)
	}
	query += " ORDER BY created_at,id"
	query += " FOR UPDATE"
	rows, err := tx.QueryContext(ctx, engine.Bind(query), args...)
	if err != nil {
		return err
	}
	type lot struct {
		id        string
		available int64
	}
	lots := []lot{}
	for rows.Next() {
		var fundingLot lot
		if err = rows.Scan(&fundingLot.id, &fundingLot.available); err != nil {
			rows.Close()
			return err
		}
		lots = append(lots, fundingLot)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	left := hold.AmountUnits
	for _, fundingLot := range lots {
		allocatedUnits := min(left, fundingLot.available)
		if allocatedUnits == 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_hold_lots(hold_id,lot_id,amount_units) VALUES(?,?,?)"), hold.ID, fundingLot.id, allocatedUnits); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_funding_lots SET reserved_units=reserved_units+? WHERE id=?"), allocatedUnits, fundingLot.id); err != nil {
			return err
		}
		left -= allocatedUnits
		if left == 0 {
			break
		}
	}
	if left > 0 {
		return ErrBillingRequired
	}
	return nil
}
func (engine *Engine) hold(ctx context.Context, tx *sql.Tx, tenant, id string) (Hold, error) {
	query := "SELECT id,tenant_id,amount_units,state,job_id,expires_at FROM commerce_holds WHERE id=? AND tenant_id=? FOR UPDATE"
	var hold Hold
	err := tx.QueryRowContext(ctx, engine.Bind(query), id, tenant).Scan(&hold.ID, &hold.TenantID, &hold.AmountUnits, &hold.State, &hold.JobID, &hold.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return hold, err
}
func (engine *Engine) ReleaseHold(ctx context.Context, tenant, id string) error {

	return engine.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := engine.lockAccount(ctx, tx, tenant); err != nil {
			return err
		}
		hold, err := engine.hold(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if hold.State != "active" || hold.JobID != "" {
			return nil
		}
		return engine.consumeHold(ctx, tx, hold, 0)
	})
}

// consumeHold releases all reservations and consumes exactly the charged amount from oldest funding lots.
func (engine *Engine) consumeHold(ctx context.Context, tx *sql.Tx, hold Hold, charge int64) error {
	if hold.State != "active" {
		return ErrConflict
	}
	if charge < 0 || charge > hold.AmountUnits {
		return errors.New("charge exceeds admitted amount")
	}
	rows, err := tx.QueryContext(ctx, engine.Bind("SELECT l.id,a.amount_units FROM commerce_hold_lots a JOIN commerce_funding_lots l ON l.id=a.lot_id WHERE a.hold_id=? ORDER BY l.created_at,l.id"), hold.ID)
	if err != nil {
		return err
	}
	type lot struct {
		id     string
		amount int64
	}
	lots := []lot{}
	for rows.Next() {
		var fundingLot lot
		if err = rows.Scan(&fundingLot.id, &fundingLot.amount); err != nil {
			rows.Close()
			return err
		}
		lots = append(lots, fundingLot)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	left := charge
	for _, fundingLot := range lots {
		consumedUnits := min(left, fundingLot.amount)
		if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_funding_lots SET remaining_units=remaining_units-?,reserved_units=reserved_units-? WHERE id=?"), consumedUnits, fundingLot.amount, fundingLot.id); err != nil {
			return err
		}
		left -= consumedUnits
	}
	if left != 0 {
		return fmt.Errorf("funding lot mismatch: %w", ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET reserved_units=reserved_units-? WHERE tenant_id=?"), hold.AmountUnits, hold.TenantID); err != nil {
		return err
	}
	state := "released"
	if charge > 0 {
		state = "consumed"
	}
	_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_holds SET state=? WHERE id=? AND state='active'"), state, hold.ID)
	return err
}
