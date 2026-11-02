package commerce

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"
)

func (e *Engine) HasCheckpoints() bool { return e.aead != nil }
func (e *Engine) InputTokenLimit() int { return e.cfg.InputTokenLimit }
func (e *Engine) LookupCall(ctx context.Context, tenant, logicalID, fingerprint string) (*Call, error) {

	return e.lookupCall(ctx, e.db, tenant, logicalID, fingerprint)
}

// LatestCall permits a resumed worker to continue after definite failures without
// scanning its entire retry history. Unknown and successful calls remain durable
// barriers to repeat dispatch, including across independent provider replicas.
func (e *Engine) LatestCall(ctx context.Context, tenant, group, fingerprint string) (*Call, error) {

	var logical string
	var attempt int64
	err := e.db.QueryRowContext(ctx, e.Bind("SELECT logical_id,call_attempt FROM commerce_calls WHERE tenant_id=? AND call_group=? ORDER BY call_attempt DESC LIMIT 1"), tenant, group).Scan(&logical, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := e.lookupCall(ctx, e.db, tenant, logical, fingerprint)
	if c != nil {
		c.Attempt = attempt
	}
	return c, err
}
func (e *Engine) lookupCall(ctx context.Context, db DBTX, tenant, logicalID, fingerprint string) (*Call, error) {
	var c Call
	var sealed []byte
	err := db.QueryRowContext(ctx, e.Bind("SELECT logical_id,fingerprint,invocation_id,state,response FROM commerce_calls WHERE tenant_id=? AND logical_id=?"), tenant, logicalID).Scan(&c.ID, &c.Fingerprint, &c.InvocationID, &c.State, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if c.Fingerprint != fingerprint {
		return nil, ErrConflict
	}
	if len(sealed) > 0 {
		if e.aead == nil {
			return nil, errors.New("checkpoint encryption key unavailable")
		}
		n := e.aead.NonceSize()
		if len(sealed) < n {
			return nil, errors.New("invalid encrypted checkpoint")
		}
		c.Response, err = e.aead.Open(nil, sealed[:n], sealed[n:], []byte(tenant+":"+logicalID))
		if err != nil {
			return nil, errors.New("checkpoint decryption failed")
		}
	}
	return &c, nil
}

// ReserveInvocationTx joins quota and invocation admission in the caller's transaction.
// The provider must dispatch only after the enclosing transaction commits.
func (e *Engine) ReserveInvocationTx(ctx context.Context, tx *sql.Tx, i Invocation) error {

	if i.ID == "" || i.TenantID == "" || i.Model == "" || i.InputTokens < 0 || i.MaxOutputTokens < 1 || i.MaxOutputTokens > 65536 || i.CallAttempt < 0 {
		return errors.New("invalid invocation reservation")
	}
	if i.Now.IsZero() {
		i.Now = time.Now()
	}
	if e.cfg.Mode == ModeEnforced && (i.LogicalCallID == "" || i.Fingerprint == "") {
		return errors.New("paid invocation requires stable call identity and bounded exact input")
	}
	exempt := false
	if i.JobID != "" {
		if i.ClaimToken == "" {
			return ErrClaimLost
		}
		q := "SELECT id,billing_exempt FROM jobs WHERE id=? AND claim_token=? AND status='running' AND tenant_id=? AND tariff_version=? AND model=?"
		{
			q += " FOR SHARE"
		}
		var id string
		var flag int
		if err := tx.QueryRowContext(ctx, e.Bind(q), i.JobID, i.ClaimToken, i.TenantID, i.TariffVersion, i.Model).Scan(&id, &flag); errors.Is(err, sql.ErrNoRows) {
			return ErrClaimLost
		} else if err != nil {
			return err
		}
		exempt = flag == 1
		if !exempt && e.cfg.Mode != ModeEnforced {
			return ErrRecoveryPaused
		}
	}
	if e.cfg.Mode == ModeEnforced && !exempt && i.InputTokens > int64(e.cfg.InputTokenLimit) {
		return ErrInputLimit
	}
	b, err := e.lockAccount(ctx, tx, i.TenantID)
	if err != nil {
		return err
	}
	if b.Suspended {
		return ErrSuspended
	}
	if !exempt {
		if err = e.admission(ctx, tx, b); err != nil {
			return err
		}
	}
	if i.LogicalCallID != "" && e.HasCheckpoints() {
		c, err := e.lookupCall(ctx, tx, i.TenantID, i.LogicalCallID, i.Fingerprint)
		if err != nil {
			return err
		}
		if c != nil {
			return ErrUnknownCall
		}
	}
	var existing string
	err = tx.QueryRowContext(ctx, e.Bind("SELECT id FROM commerce_invocations WHERE id=?"), i.ID).Scan(&existing)
	if err == nil {
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	amount := int64(0)
	var rate RateCard
	if i.TariffVersion != "" {
		rate, err = e.rate(ctx, tx, i.TariffVersion, "")
		if err != nil {
			return err
		}
		if rate.Model != i.Model {
			return ErrConflict
		}
	} else if e.cfg.Mode == ModeEnforced && !exempt {
		return errors.New("queued work requires a tariff snapshot")
	}
	if e.cfg.Mode == ModeEnforced && !exempt {
		amount, err = Estimate(rate, i.InputTokens, i.MaxOutputTokens)
		if err != nil {
			return err
		}
	}
	holdID := ""
	if i.HoldID != "" {
		h, err := e.hold(ctx, tx, i.TenantID, i.HoldID)
		if err != nil {
			return err
		}
		if h.State == "active" && (h.JobID == "" || h.JobID == i.JobID) && h.AmountUnits >= amount {
			holdID = h.ID
		} else if h.State == "active" {
			return ErrConflict
		}
	}
	if holdID == "" {
		h, err := e.createHold(ctx, tx, b, "invocation:"+i.ID, "invocation", amount, i.JobID, "")
		if err != nil {
			return err
		}
		holdID = h.ID
	}
	disposition := "unresolved"
	if exempt {
		disposition = "legacy_nonbillable"
	}
	if e.cfg.Mode == ModeOff {
		disposition = "nonbillable"
	} else if e.cfg.Mode == ModeShadow {
		disposition = "shadow_unresolved"
	}
	if _, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_invocations(id,tenant_id,logical_call_id,fingerprint,operation_id,job_id,model,tariff_version,hold_id,billing_disposition,billing_exempt,billing_mode,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)"), i.ID, i.TenantID, i.LogicalCallID, i.Fingerprint, i.OperationID, i.JobID, i.Model, i.TariffVersion, holdID, disposition, boolFlag(exempt), e.cfg.Mode, i.Now.UnixMilli()); err != nil {
		return err
	}
	if i.LogicalCallID != "" && e.HasCheckpoints() {
		_, err = tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_calls(tenant_id,logical_id,fingerprint,invocation_id,state,job_id,created_at,call_group,call_attempt) VALUES(?,?,?,?,'unknown',?,?,?,?)"), i.TenantID, i.LogicalCallID, i.Fingerprint, i.ID, i.JobID, i.Now.UnixMilli(), i.CallGroup, i.CallAttempt)
		if err != nil {
			return err
		}
	}
	if i.JobID != "" {
		// Account/lot locks may have waited beyond the lease deadline. Evaluate
		// the database clock after all admission locks, while the claim row is
		// still protected, rather than trusting a caller-sampled timestamp.
		var live bool
		if err = tx.QueryRowContext(ctx, "SELECT lease_until>FLOOR(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT FROM jobs WHERE id=$1 AND claim_token=$2 AND status='running'", i.JobID, i.ClaimToken).Scan(&live); errors.Is(err, sql.ErrNoRows) {
			return ErrClaimLost
		} else if err != nil {
			return err
		}
		if !live {
			return ErrClaimLost
		}
	}
	return err
}

// SettleInvocationTx commits usage, checkpoint, journal and hold release together.
// Settlement intentionally does not require a live job claim: already dispatched
// provider work belongs to the financial ledger even after worker ownership changes.
func (e *Engine) SettleInvocationTx(ctx context.Context, tx *sql.Tx, id, outcome string, u UsageReport) error {

	if outcome != "success" && outcome != "failed" {
		return errors.New("invalid invocation outcome")
	}
	if len(u.Response) > 4*1024*1024 {
		return errors.New("response checkpoint exceeds limit")
	}
	var accountTenant string
	if err := tx.QueryRowContext(ctx, e.Bind("SELECT tenant_id FROM commerce_invocations WHERE id=?"), id).Scan(&accountTenant); err != nil {
		return err
	}
	if _, err := e.lockAccount(ctx, tx, accountTenant); err != nil {
		return err
	}
	q := "SELECT tenant_id,logical_call_id,tariff_version,hold_id,outcome,usage_known,billing_disposition,input_tokens,cached_tokens,output_tokens,thinking_tokens,total_tokens,billing_exempt,billing_mode FROM commerce_invocations WHERE id=? FOR UPDATE"
	var tenant, logical, tariff, holdID, existing, disposition, mode string
	var known, exempt int
	var prev UsageReport
	if err := tx.QueryRowContext(ctx, e.Bind(q), id).Scan(&tenant, &logical, &tariff, &holdID, &existing, &known, &disposition, &prev.InputTokens, &prev.CachedTokens, &prev.OutputTokens, &prev.ThinkingTokens, &prev.TotalTokens, &exempt, &mode); err != nil {
		return err
	}
	if existing != "unknown" {
		if existing != outcome {
			return ErrConflict
		}
		if known != 0 {
			if !u.Known || u.InputTokens != prev.InputTokens || u.CachedTokens != prev.CachedTokens || u.OutputTokens != prev.OutputTokens || u.ThinkingTokens != prev.ThinkingTokens || u.TotalTokens != prev.TotalTokens {
				return ErrConflict
			}
			return nil
		}
		if !u.Known {
			return nil
		}
	}
	h, err := e.hold(ctx, tx, tenant, holdID)
	if err != nil {
		return err
	}
	price := int64(0)
	invalidUsage := false
	if outcome == "success" && u.Known {
		if tariff != "" {
			r, err := e.rate(ctx, tx, tariff, "")
			if err != nil {
				return err
			}
			price, err = Price(r, u)
			if err != nil {
				invalidUsage = true
			}
		} else {
			if _, err := Price(RateCard{}, u); err != nil {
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
	case !u.Known:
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
	case h.State != "active":
		disposition = "platform_expense"
	default:
		disposition = "charged"
		charge = min(price, h.AmountUnits)
		if price > h.AmountUnits {
			disposition = "charged_capped"
		}
	}
	if h.State == "active" && (outcome == "failed" || (u.Known && !invalidUsage)) {
		consume := int64(0)
		if mode == ModeEnforced && exempt == 0 {
			consume = charge
		}
		if err = e.consumeHold(ctx, tx, h, consume); err != nil {
			return err
		}
		if consume > 0 {
			if _, err = e.post(ctx, tx, tenant, "invocation:"+id, "usage", id, "measured provider generation", consume, false); err != nil {
				return err
			}
		}
	}
	usageKnown := 0
	if u.Known {
		usageKnown = 1
	}
	if _, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_invocations SET outcome=?,usage_known=?,billing_disposition=?,actual_model=?,input_tokens=?,cached_tokens=?,output_tokens=?,thinking_tokens=?,total_tokens=?,charge_units=?,settled_at=? WHERE id=?"), outcome, usageKnown, disposition, u.ActualModel, u.InputTokens, u.CachedTokens, u.OutputTokens, u.ThinkingTokens, u.TotalTokens, charge, time.Now().UnixMilli(), id); err != nil {
		return err
	}
	if logical != "" && e.HasCheckpoints() {
		state := outcome
		var encrypted any
		if outcome == "success" {
			nonce := make([]byte, e.aead.NonceSize())
			if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
				return err
			}
			encrypted = e.aead.Seal(nonce, nonce, u.Response, []byte(tenant+":"+logical))
		}
		_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_calls SET state=?,response=? WHERE tenant_id=? AND logical_id=? AND invocation_id=?"), state, encrypted, tenant, logical, id)
	}
	return err
}
func (e *Engine) ListUsage(ctx context.Context, tenant string, p Page) ([]Usage, error) {

	limit, before := page(p)
	q := "SELECT id,tenant_id,logical_call_id,job_id,operation_id,model,actual_model,tariff_version,outcome,usage_known,billing_disposition,input_tokens,cached_tokens,output_tokens,thinking_tokens,total_tokens,charge_units,created_at FROM commerce_invocations WHERE tenant_id=?"
	args := []any{tenant}
	if before != "" {
		q += " AND (created_at,id)<(SELECT created_at,id FROM commerce_invocations WHERE id=? AND tenant_id=?)"
		args = append(args, before, tenant)
	}
	q += " ORDER BY created_at DESC,id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := e.db.QueryContext(ctx, e.Bind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Usage{}
	for rows.Next() {
		var u Usage
		var known int
		if err = rows.Scan(&u.ID, &u.TenantID, &u.LogicalCallID, &u.JobID, &u.OperationID, &u.Model, &u.ActualModel, &u.TariffVersion, &u.Outcome, &known, &u.Disposition, &u.InputTokens, &u.CachedTokens, &u.OutputTokens, &u.ThinkingTokens, &u.TotalTokens, &u.ChargeUnits, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.UsageKnown = known != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

// Maintain releases unresolved customer holds after 24 hours without estimating
// charges and removes completed-job response content after its retention window.
func (e *Engine) Maintain(ctx context.Context, now time.Time) error {

	rows, err := e.db.QueryContext(ctx, e.Bind("SELECT DISTINCT h.tenant_id,h.id FROM commerce_holds h WHERE h.state='active' AND h.kind<>'refund' AND h.expires_at<=? ORDER BY h.tenant_id,h.id LIMIT 200"), now.UnixMilli())
	if err != nil {
		return err
	}
	type item struct{ tenant, id string }
	items := []item{}
	for rows.Next() {
		var i item
		if err = rows.Scan(&i.tenant, &i.id); err != nil {
			rows.Close()
			return err
		}
		items = append(items, i)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, i := range items {
		if err = e.withTx(ctx, func(tx *sql.Tx) error {
			if _, err := e.lockAccount(ctx, tx, i.tenant); err != nil {
				return err
			}
			h, err := e.hold(ctx, tx, i.tenant, i.id)
			if err != nil {
				return err
			}
			if h.State != "active" {
				return nil
			}
			if err = e.consumeHold(ctx, tx, h, 0); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, e.Bind("UPDATE commerce_invocations SET billing_disposition='platform_expense' WHERE hold_id=? AND billing_disposition IN('unresolved','shadow_unresolved')"), i.id)
			return err
		}); err != nil {
			return err
		}
	}
	// Jobs are owned by Core and can be absent in isolated ledger tests.
	var jobsExists bool
	{
		err = e.db.QueryRowContext(ctx, "SELECT to_regclass('jobs') IS NOT NULL").Scan(&jobsExists)
	}

	if err != nil {
		return err
	}
	if jobsExists {
		unusedRows, scanErr := e.db.QueryContext(ctx, "SELECT h.tenant_id,h.id FROM commerce_holds h JOIN jobs j ON j.id=h.job_id WHERE h.kind='audio' AND h.state='active' AND j.status IN('done','dead') AND NOT EXISTS(SELECT 1 FROM commerce_invocations i WHERE i.hold_id=h.id) ORDER BY h.tenant_id,h.id LIMIT 200")
		if scanErr != nil {
			return scanErr
		}
		unused := []item{}
		for unusedRows.Next() {
			var i item
			if scanErr = unusedRows.Scan(&i.tenant, &i.id); scanErr != nil {
				unusedRows.Close()
				return scanErr
			}
			unused = append(unused, i)
		}
		scanErr = unusedRows.Err()
		unusedRows.Close()
		if scanErr != nil {
			return scanErr
		}
		for _, i := range unused {
			if err = e.withTx(ctx, func(tx *sql.Tx) error {
				if _, err := e.lockAccount(ctx, tx, i.tenant); err != nil {
					return err
				}
				h, err := e.hold(ctx, tx, i.tenant, i.id)
				if err != nil {
					return err
				}
				if h.State != "active" {
					return nil
				}
				var invocations int
				if err = tx.QueryRowContext(ctx, e.Bind("SELECT COUNT(*) FROM commerce_invocations WHERE hold_id=?"), i.id).Scan(&invocations); err != nil {
					return err
				}
				if invocations > 0 {
					return nil
				}
				return e.consumeHold(ctx, tx, h, 0)
			}); err != nil {
				return err
			}
		}
		_, err = e.db.ExecContext(ctx, e.Bind("UPDATE commerce_calls SET terminal_at=? WHERE terminal_at IS NULL AND job_id<>'' AND EXISTS(SELECT 1 FROM jobs WHERE jobs.id=commerce_calls.job_id AND jobs.status IN('done','dead'))"), now.UnixMilli())
		if err != nil {
			return err
		}
	}
	_, err = e.db.ExecContext(ctx, e.Bind("UPDATE commerce_calls SET response=NULL,state=CASE WHEN state='success' THEN 'expired' ELSE state END WHERE (terminal_at IS NOT NULL AND terminal_at<=?) OR (job_id='' AND created_at<=?)"), now.Add(-24*time.Hour).UnixMilli(), now.Add(-24*time.Hour).UnixMilli())
	return err
}
func (e *Engine) CheckInvariants(ctx context.Context) error {

	var n int
	for _, q := range []string{
		"SELECT COUNT(*) FROM (SELECT journal_id FROM commerce_entries GROUP BY journal_id HAVING SUM(amount_units)<>0) x",
		"SELECT COUNT(*) FROM commerce_accounts a WHERE a.balance_units<>COALESCE((SELECT SUM(amount_units) FROM commerce_entries WHERE account='customer:'||a.tenant_id),0)",
		"SELECT COUNT(*) FROM commerce_accounts a WHERE a.reserved_units<>COALESCE((SELECT SUM(amount_units) FROM commerce_holds h WHERE h.tenant_id=a.tenant_id AND state='active'),0)",
		"SELECT COUNT(*) FROM commerce_accounts a WHERE a.balance_units<>COALESCE((SELECT SUM(remaining_units) FROM commerce_funding_lots l WHERE l.tenant_id=a.tenant_id),0)",
		"SELECT COUNT(*) FROM commerce_funding_lots l WHERE l.reserved_units<>COALESCE((SELECT SUM(a.amount_units) FROM commerce_hold_lots a JOIN commerce_holds h ON h.id=a.hold_id WHERE a.lot_id=l.id AND h.state='active'),0)",
		"SELECT COUNT(*) FROM commerce_holds h WHERE h.amount_units<>COALESCE((SELECT SUM(amount_units) FROM commerce_hold_lots WHERE hold_id=h.id),0)",
	} {
		if err := e.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("commerce invariant violation: %d records", n)
		}
	}
	return nil
}

func boolFlag(b bool) int {
	if b {
		return 1
	}
	return 0
}
