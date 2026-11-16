package accounting

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/pricing"
)

// ReserveInvocationTx joins account selection and invocation admission in the
// caller's transaction. The provider must dispatch only after it commits.
func (engine *Engine) ReserveInvocationTx(ctx context.Context, tx *sql.Tx, invocation Invocation) error {
	if invocation.ID == "" || invocation.TenantID == "" || invocation.Model == "" || invocation.EstimatedNeurons < 1 || invocation.CallAttempt < 0 {
		return errors.New("invalid invocation reservation")
	}
	if invocation.Now.IsZero() {
		invocation.Now = time.Now()
	}
	if engine.cfg.Mode == ModeEnforced && (invocation.LogicalCallID == "" || invocation.Fingerprint == "") {
		return errors.New("paid invocation requires a stable call identity")
	}
	exempt := false
	ceiling := engine.cfg.TaskNeuronCeilings.For(invocation.Task)
	var jobCeiling int64
	if invocation.JobID != "" {
		if invocation.ClaimToken == "" {
			return ErrClaimLost
		}
		query := "SELECT id,billing_exempt,neuron_ceiling FROM jobs WHERE id=? AND claim_token=? AND status='running' AND tenant_id=? AND tariff_version=?"
		{
			query += " FOR SHARE"
		}
		var id string
		var flag int
		if err := tx.QueryRowContext(ctx, engine.Bind(query), invocation.JobID, invocation.ClaimToken, invocation.TenantID, invocation.TariffVersion).Scan(&id, &flag, &jobCeiling); errors.Is(err, sql.ErrNoRows) {
			return ErrClaimLost
		} else if err != nil {
			return err
		}
		exempt = flag == 1
		if jobCeiling > 0 {
			ceiling = jobCeiling
		}
		if !exempt && engine.cfg.Mode != ModeEnforced {
			return ErrRecoveryPaused
		}
	}
	if engine.cfg.Mode == ModeEnforced && !exempt && invocation.EstimatedNeurons > min(ceiling, engine.cfg.MaxCallNeurons) {
		return ErrInputLimit
	}
	balance, err := engine.lockAccount(ctx, tx, invocation.TenantID)
	if err != nil {
		return err
	}
	if balance.Suspended {
		return ErrSuspended
	}
	if !exempt {
		if err = engine.admission(ctx, tx, balance); err != nil {
			return err
		}
	}
	if invocation.LogicalCallID != "" && engine.HasCheckpoints() {
		checkpoint, err := engine.lookupCall(ctx, tx, invocation.TenantID, invocation.LogicalCallID, invocation.Fingerprint)
		if err != nil {
			return err
		}
		if checkpoint != nil {
			return ErrUnknownCall
		}
	}
	var existing string
	err = tx.QueryRowContext(ctx, engine.Bind("SELECT id FROM commerce_invocations WHERE id=?"), invocation.ID).Scan(&existing)
	if err == nil {
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	amount := int64(0)
	var rate RateCard
	if invocation.TariffVersion != "" {
		rate, err = engine.rate(ctx, tx, invocation.TariffVersion)
		if err != nil {
			return err
		}
	} else if engine.cfg.Mode == ModeEnforced && !exempt {
		return errors.New("queued work requires a tariff snapshot")
	}
	if engine.cfg.Mode == ModeEnforced && !exempt {
		amount, err = pricing.Price(rate, max(invocation.EstimatedNeurons, jobCeiling))
		if err != nil {
			return err
		}
	}
	holdID := ""
	if invocation.HoldID != "" {
		hold, err := engine.hold(ctx, tx, invocation.TenantID, invocation.HoldID)
		if err != nil {
			return err
		}
		if hold.State == "active" && (hold.JobID == "" || hold.JobID == invocation.JobID) && hold.AmountUnits >= amount {
			holdID = hold.ID
		} else if hold.State == "active" {
			return ErrConflict
		}
	}
	if holdID == "" {
		hold, err := engine.createHold(ctx, tx, balance, "invocation:"+invocation.ID, "invocation", amount, invocation.JobID, "")
		if err != nil {
			return err
		}
		holdID = hold.ID
	}
	disposition := "unresolved"
	if exempt {
		disposition = "exempt"
	}
	if engine.cfg.Mode == ModeOff {
		disposition = "nonbillable"
	} else if engine.cfg.Mode == ModeShadow {
		disposition = "shadow_unresolved"
	}
	if _, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_invocations(id,tenant_id,logical_call_id,fingerprint,operation_id,job_id,model,tariff_version,hold_id,billing_disposition,billing_exempt,billing_mode,estimated_neurons,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)"), invocation.ID, invocation.TenantID, invocation.LogicalCallID, invocation.Fingerprint, invocation.OperationID, invocation.JobID, invocation.Model, invocation.TariffVersion, holdID, disposition, boolFlag(exempt), engine.cfg.Mode, invocation.EstimatedNeurons, invocation.Now.UnixMilli()); err != nil {
		return err
	}
	if invocation.LogicalCallID != "" && engine.HasCheckpoints() {
		_, err = tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_calls(tenant_id,logical_id,fingerprint,invocation_id,state,job_id,created_at,call_group,call_attempt) VALUES(?,?,?,?,'unknown',?,?,?,?)"), invocation.TenantID, invocation.LogicalCallID, invocation.Fingerprint, invocation.ID, invocation.JobID, invocation.Now.UnixMilli(), invocation.CallGroup, invocation.CallAttempt)
		if err != nil {
			return err
		}
	}
	if invocation.JobID != "" {
		// Account/lot locks may have waited beyond the lease deadline. Evaluate
		// the database clock after all admission locks, while the claim row is
		// still protected, rather than trusting a caller-sampled timestamp.
		var live bool
		if err = tx.QueryRowContext(ctx, "SELECT lease_until>FLOOR(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT FROM jobs WHERE id=$1 AND claim_token=$2 AND status='running'", invocation.JobID, invocation.ClaimToken).Scan(&live); errors.Is(err, sql.ErrNoRows) {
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
