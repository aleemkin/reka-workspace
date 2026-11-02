package accounting

import (
	"context"
	"database/sql"
	"errors"
)

func (engine *Engine) CompleteRefund(ctx context.Context, id, gatewayID, state string) (Refund, error) {

	var out Refund
	if state != "pending" && state != "processed" && state != "failed" && state != "unknown" {
		return out, errors.New("invalid refund state")
	}
	err := engine.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = scanRefund(tx.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
		if err != nil {
			return err
		}
		if _, err = engine.lockAccount(ctx, tx, out.TenantID); err != nil {
			return err
		}
		out, err = scanRefund(tx.QueryRowContext(ctx, engine.Bind("SELECT "+refundCols+" FROM commerce_refunds WHERE id=?"), id))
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
		if err = tx.QueryRowContext(ctx, engine.Bind("SELECT hold_id FROM commerce_refunds WHERE id=?"), id).Scan(&holdID); err != nil {
			return err
		}
		if holdID == "" {
			// Gateway-dashboard refunds have no customer hold. The account was
			// frozen on ingestion; verified cash reversal is accounted explicitly.
			if state == "processed" {
				if err = engine.reverseExternalRefund(ctx, tx, out); err != nil {
					return err
				}
			}
		} else if state == "processed" || state == "failed" {
			hold, err := engine.hold(ctx, tx, out.TenantID, holdID)
			if err != nil {
				return err
			}
			charge := int64(0)
			if state == "processed" {
				charge = hold.AmountUnits
			}
			if err = engine.consumeHold(ctx, tx, hold, charge); err != nil {
				return err
			}
			if charge > 0 {
				if _, err = engine.post(ctx, tx, out.TenantID, "refund:"+id, "refund", gatewayID, "verified refund", charge, false); err != nil {
					return err
				}
			}
		}
		var gateway any
		if gatewayID != "" {
			gateway = gatewayID
		}
		_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_refunds SET gateway_refund_id=?,state=? WHERE id=?"), gateway, state, id)
		out.GatewayRefundID = gatewayID
		out.State = state
		return err
	})
	return out, err
}
