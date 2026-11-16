package accounting

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/money"
)

func (engine *Engine) ApplyDispute(ctx context.Context, disputeID, paymentID string, amountPaise int64, state string) error {

	if disputeID == "" || paymentID == "" || amountPaise <= 0 {
		return errors.New("invalid dispute")
	}
	var tenant string
	var paid int64
	if err := engine.db.QueryRowContext(ctx, engine.Bind("SELECT tenant_id,amount_paise FROM commerce_checkouts WHERE payment_id=? AND state='captured'"), paymentID).Scan(&tenant, &paid); err != nil {
		return err
	}
	if amountPaise > paid {
		return ErrConflict
	}
	state = strings.ToLower(state)
	return engine.withTx(ctx, func(tx *sql.Tx) error {
		b, err := engine.lockAccount(ctx, tx, tenant)
		if err != nil {
			return err
		}
		var previousPayment, previousState string
		var previousAmount int64
		err = tx.QueryRowContext(ctx, engine.Bind("SELECT payment_id,amount_paise,state FROM commerce_disputes WHERE id=?"), disputeID).Scan(&previousPayment, &previousAmount, &previousState)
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
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_disputes(id,tenant_id,payment_id,amount_paise,state,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET state=excluded.state"), disputeID, tenant, paymentID, amountPaise, state, time.Now().UnixMilli()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET suspended=1 WHERE tenant_id=?"), tenant); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_audit(id,tenant_id,action,reason,created_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO NOTHING"), "dispute:"+disputeID+":"+state, tenant, "payment_dispute", paymentID+":"+state, time.Now().UnixMilli()); err != nil {
			return err
		}
		if state != "lost" {
			return nil
		}
		amount, err := money.Multiply(amountPaise, UnitsPerPaise)
		if err != nil {
			return err
		}
		var available int64
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT COALESCE(SUM(remaining_units-reserved_units),0) FROM commerce_funding_lots WHERE tenant_id=? AND payment_id=?"), tenant, paymentID).Scan(&available); err != nil {
			return err
		}
		reversed := min(available, amount)
		if reversed > 0 {
			h, err := engine.createHold(ctx, tx, b, "dispute:"+disputeID, "dispute", reversed, "", paymentID)
			if err != nil {
				return err
			}
			if err = engine.consumeHold(ctx, tx, h, reversed); err != nil {
				return err
			}
		}
		journalID := uid()
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_journal(id,event_key,tenant_id,kind,amount_units,reference,reason,created_at) VALUES(?,?,?,'dispute',?,?,?,?)"), journalID, "dispute:"+disputeID, tenant, amount, paymentID, "verified lost dispute", time.Now().UnixMilli()); err != nil {
			return err
		}
		if reversed > 0 {
			if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journalID, "customer:"+tenant, -reversed); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_accounts SET balance_units=balance_units-? WHERE tenant_id=?"), reversed, tenant); err != nil {
				return err
			}
		}
		if loss := amount - reversed; loss > 0 {
			if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journalID, "platform:dispute_loss", -loss); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_entries(journal_id,account,amount_units) VALUES(?,?,?)"), journalID, "platform:gateway_reversal", amount); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_disputes SET reversed_units=? WHERE id=?"), reversed, disputeID)
		return err
	})
}
