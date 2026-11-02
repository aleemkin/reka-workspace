package quota

import (
	"context"
	"database/sql"
	"errors"
	"time"
	_ "time/tzdata"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	provider "github.com/aleemkin/reka-contracts/invocation"
	telemetry "github.com/aleemkin/reka-platform/transport"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Reserve atomically accounts for exactly one upstream attempt. Reusing an ID
// does not consume quota again. Failed and unknown requests retain conservative
// token reservations because the provider may have executed them.
func (ledger *Ledger) Reserve(ctx context.Context, id, project string, request provider.GenerateRequest, attempt int, now time.Time) (wait time.Duration, err error) {
	ctx, finish := telemetry.Start(ctx, "llm.quota.reserve")
	defer func() { finish(err) }()
	if id == "" || project == "" || request.Model == "" || request.MaxTokens < 0 || request.MaxTokens > 65536 || (request.ExactInputKnown && request.ExactInputTokens < 0) {
		return 0, provider.ErrInvalidLimits
	}
	if ledger.commerce != nil && ledger.commerce.Mode() == commerce.ModeEnforced && !request.ExactInputKnown {
		return 0, errors.New("paid invocation requires exact input token counting")
	}
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var existing string
	err = tx.QueryRowContext(ctx, ledger.bind("SELECT id FROM llm_upstream_invocations WHERE id=?"), id).Scan(&existing)
	if err == nil {
		if ledger.commerce != nil && ledger.commerce.HasCheckpoints() && request.LogicalCallID != "" {
			return 0, commerce.ErrUnknownCall
		}
		return 0, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, ledger.bind("INSERT INTO llm_project_quota(project,model) VALUES(?,?) ON CONFLICT(project,model) DO NOTHING"), project, request.Model)
	if err != nil {
		return 0, err
	}
	query := "SELECT next_at,minute_at,minute_tokens,day_at,day_requests,day_tokens FROM llm_project_quota WHERE project=? AND model=? FOR UPDATE"
	var next, minute, minuteTokens, day, dayRequests, dayTokens int64
	if err = tx.QueryRowContext(ctx, ledger.bind(query), project, request.Model).Scan(&next, &minute, &minuteTokens, &day, &dayRequests, &dayTokens); err != nil {
		return 0, err
	}
	// Recheck after obtaining the quota row lock; concurrent retries with the
	// same invocation ID cannot consume a second reservation.
	err = tx.QueryRowContext(ctx, ledger.bind("SELECT id FROM llm_upstream_invocations WHERE id=?"), id).Scan(&existing)
	if err == nil {
		if ledger.commerce != nil && ledger.commerce.HasCheckpoints() && request.LogicalCallID != "" {
			return 0, commerce.ErrUnknownCall
		}
		return 0, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	nowMs := now.UnixMilli()
	minuteNow := now.Truncate(time.Minute).UnixMilli()
	// Gemini daily request quota follows Pacific midnight, including DST.
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return 0, err
	}
	local := now.In(pacific)
	dayNow := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, pacific)
	if minute != minuteNow {
		minute = minuteNow
		minuteTokens = 0
	}
	if day != dayNow.UnixMilli() {
		day = dayNow.UnixMilli()
		dayRequests = 0
		dayTokens = 0
	}
	estimatedInput := int64(len(request.Prompt)) + int64(len(request.SystemInstruction))
	if request.ExactInputKnown {
		estimatedInput = int64(request.ExactInputTokens)
	}
	limits, err := ledger.persistedLimits(ctx, tx, project, request.Model, now)
	if err != nil {
		return 0, err
	}
	estimated := estimatedInput + int64(max(request.MaxTokens, 1))
	turn, pool, streak, err := ledger.fairTurn(ctx, tx, project, request, now)
	if err != nil {
		return 0, err
	}
	if next > nowMs {
		if err = tx.Commit(); err != nil {
			return 0, err
		}
		return time.Duration(next-nowMs) * time.Millisecond, nil
	}
	if !turn {
		if err = tx.Commit(); err != nil {
			return 0, err
		}
		return 100 * time.Millisecond, nil
	}
	if limits.TPM > 0 && minuteTokens+estimatedInput > int64(limits.TPM) {
		return 0, &QuotaError{At: time.UnixMilli(minute).Add(time.Minute)}
	}
	if (limits.RPD > 0 && dayRequests >= int64(limits.RPD)) || (limits.TPD > 0 && dayTokens+estimated > int64(limits.TPD)) {
		return 0, &QuotaError{At: dayNow.AddDate(0, 0, 1)}
	}
	_, err = tx.ExecContext(ctx, ledger.bind("UPDATE llm_project_quota SET next_at=?,minute_at=?,minute_tokens=?,day_at=?,day_requests=?,day_tokens=? WHERE project=? AND model=?"), nowMs+max(int64(1), 60000/int64(limits.RPM)), minute, minuteTokens+estimatedInput, day, dayRequests+1, dayTokens+estimated, project, request.Model)
	if err != nil {
		return 0, err
	}
	if ledger.commerce != nil {
		if err = ledger.commerce.ReserveInvocationTx(ctx, tx, commerce.Invocation{ID: id, TenantID: request.TenantID, LogicalCallID: request.LogicalCallID, Fingerprint: request.InputFingerprint, OperationID: request.OperationID, JobID: request.JobID, ClaimToken: request.ClaimToken, Model: request.Model, TariffVersion: request.TariffVersion, HoldID: request.HoldID, Pool: request.Pool, CallGroup: request.CallGroup, CallAttempt: request.CallAttempt, InputTokens: estimatedInput, MaxOutputTokens: int64(max(request.MaxTokens, 1)), Now: now}); err != nil {
			return 0, err
		}
	}
	inserted, err := tx.ExecContext(ctx, ledger.bind("INSERT INTO llm_upstream_invocations(id,tenant_id,operation_id,job_id,purpose,project,model,attempt,reserved_at,outcome,reserved_tokens,reserved_input_tokens,logical_call_id,tariff_version,hold_id,input_fingerprint,billing_disposition) VALUES(?,?,?,?,?,?,?,?,?,'unknown',?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING"), id, request.TenantID, request.OperationID, request.JobID, request.Purpose, project, request.Model, attempt, nowMs, estimated, estimatedInput, request.LogicalCallID, request.TariffVersion, request.HoldID, request.InputFingerprint, "unresolved")
	if err != nil {
		return 0, err
	}
	if affected, err := inserted.RowsAffected(); err != nil {
		return 0, err
	} else if affected != 1 {
		return 0, errors.New("invocation reservation conflict")
	}
	if err = ledger.finishTurn(ctx, tx, project, request, pool, streak); err != nil {
		return 0, err
	}
	return 0, tx.Commit()
}

// Cooldown applies provider 429 backpressure to all replicas and API keys.
func (ledger *Ledger) Cooldown(ctx context.Context, project, model string, until time.Time) (err error) {
	ctx, finish := telemetry.Start(ctx, "llm.quota.cooldown")
	defer func() { finish(err) }()
	_, err = ledger.db.ExecContext(ctx, ledger.bind("UPDATE llm_project_quota SET next_at=CASE WHEN next_at<? THEN ? ELSE next_at END WHERE project=? AND model=?"), until.UnixMilli(), until.UnixMilli(), project, model)
	return err
}
