package accounting

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"time"

	"github.com/aleemkin/reka-commerce/pricing"
)

// SettleInvocationTx commits usage, checkpoint, journal and hold release together.
// Settlement intentionally does not require a live job claim: already dispatched
// provider work belongs to the financial ledger even after worker ownership changes.
func (engine *Engine) SettleInvocationTx(ctx context.Context, tx *sql.Tx, id, outcome string, usage UsageReport) error {

	if outcome != "success" && outcome != "failed" {
		return errors.New("invalid invocation outcome")
	}
	if len(usage.Response) > 4*1024*1024 {
		return errors.New("response checkpoint exceeds limit")
	}
	var accountTenant string
	if err := tx.QueryRowContext(ctx, engine.Bind("SELECT tenant_id FROM commerce_invocations WHERE id=?"), id).Scan(&accountTenant); err != nil {
		return err
	}
	if _, err := engine.lockAccount(ctx, tx, accountTenant); err != nil {
		return err
	}
	query := "SELECT tenant_id,logical_call_id,tariff_version,hold_id,outcome,usage_known,billing_disposition,input_tokens,cached_tokens,output_tokens,thinking_tokens,total_tokens,billing_exempt,billing_mode FROM commerce_invocations WHERE id=? FOR UPDATE"
	var tenant, logical, tariff, holdID, existing, disposition, mode string
	var known, exempt int
	var previousUsage UsageReport
	if err := tx.QueryRowContext(ctx, engine.Bind(query), id).Scan(&tenant, &logical, &tariff, &holdID, &existing, &known, &disposition, &previousUsage.InputTokens, &previousUsage.CachedTokens, &previousUsage.OutputTokens, &previousUsage.ThinkingTokens, &previousUsage.TotalTokens, &exempt, &mode); err != nil {
		return err
	}
	if existing != "unknown" {
		if existing != outcome {
			return ErrConflict
		}
		if known != 0 {
			if !usage.Known || usage.InputTokens != previousUsage.InputTokens || usage.CachedTokens != previousUsage.CachedTokens || usage.OutputTokens != previousUsage.OutputTokens || usage.ThinkingTokens != previousUsage.ThinkingTokens || usage.TotalTokens != previousUsage.TotalTokens {
				return ErrConflict
			}
			return nil
		}
		if !usage.Known {
			return nil
		}
	}
	hold, err := engine.hold(ctx, tx, tenant, holdID)
	if err != nil {
		return err
	}
	price := int64(0)
	invalidUsage := false
	if outcome == "success" && usage.Known {
		if tariff != "" {
			rate, err := engine.rate(ctx, tx, tariff, "")
			if err != nil {
				return err
			}
			price, err = pricing.Price(rate, usage)
			if err != nil {
				invalidUsage = true
			}
		} else {
			if _, err := pricing.Price(RateCard{}, usage); err != nil {
				invalidUsage = true
			}
		}
	}
	charge := int64(0)
	switch {
	case outcome == "failed":
		disposition = "failed"
	case invalidUsage:
		// Preserve the provider's raw evidence and response without inventing
		// a charge. Its customer hold expires through ordinary maintenance.
		disposition = "invalid_usage"
	case !usage.Known:
		if mode == ModeEnforced {
			disposition = "unresolved"
		} else {
			disposition = "shadow_unresolved"
		}
	case exempt == 1:
		disposition = "legacy_nonbillable"
	case mode == ModeOff:
		disposition = "nonbillable"
	case mode == ModeShadow:
		disposition = "shadow"
		charge = price
	case hold.State != "active":
		disposition = "platform_expense"
	default:
		disposition = "charged"
		charge = min(price, hold.AmountUnits)
		if price > hold.AmountUnits {
			disposition = "charged_capped"
		}
	}
	if hold.State == "active" && (outcome == "failed" || (usage.Known && !invalidUsage)) {
		consume := int64(0)
		if mode == ModeEnforced && exempt == 0 {
			consume = charge
		}
		if err = engine.consumeHold(ctx, tx, hold, consume); err != nil {
			return err
		}
		if consume > 0 {
			if _, err = engine.post(ctx, tx, tenant, "invocation:"+id, "usage", id, "measured provider generation", consume, false); err != nil {
				return err
			}
		}
	}
	usageKnown := 0
	if usage.Known {
		usageKnown = 1
	}
	if _, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_invocations SET outcome=?,usage_known=?,billing_disposition=?,actual_model=?,input_tokens=?,cached_tokens=?,output_tokens=?,thinking_tokens=?,total_tokens=?,charge_units=?,settled_at=? WHERE id=?"), outcome, usageKnown, disposition, usage.ActualModel, usage.InputTokens, usage.CachedTokens, usage.OutputTokens, usage.ThinkingTokens, usage.TotalTokens, charge, time.Now().UnixMilli(), id); err != nil {
		return err
	}
	if logical != "" && engine.HasCheckpoints() {
		state := outcome
		var encrypted any
		if outcome == "success" {
			nonce := make([]byte, engine.aead.NonceSize())
			if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
				return err
			}
			encrypted = engine.aead.Seal(nonce, nonce, usage.Response, []byte(tenant+":"+logical))
		}
		_, err = tx.ExecContext(ctx, engine.Bind("UPDATE commerce_calls SET state=?,response=? WHERE tenant_id=? AND logical_id=? AND invocation_id=?"), state, encrypted, tenant, logical, id)
	}
	return err
}

func boolFlag(enabled bool) int {
	if enabled {
		return 1
	}
	return 0
}
