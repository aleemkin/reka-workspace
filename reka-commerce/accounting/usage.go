package accounting

import (
	"context"
)

func (engine *Engine) ListUsage(ctx context.Context, tenant string, pagination Page) ([]Usage, error) {

	limit, before := page(pagination)
	q := "SELECT id,tenant_id,logical_call_id,job_id,operation_id,model,actual_model,tariff_version,outcome,usage_known,billing_disposition,input_tokens,cached_tokens,output_tokens,thinking_tokens,total_tokens,charge_units,created_at FROM commerce_invocations WHERE tenant_id=?"
	args := []any{tenant}
	if before != "" {
		q += " AND (created_at,id)<(SELECT created_at,id FROM commerce_invocations WHERE id=? AND tenant_id=?)"
		args = append(args, before, tenant)
	}
	q += " ORDER BY created_at DESC,id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := engine.db.QueryContext(ctx, engine.Bind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Usage{}
	for rows.Next() {
		var usage Usage
		var known int
		if err = rows.Scan(&usage.ID, &usage.TenantID, &usage.LogicalCallID, &usage.JobID, &usage.OperationID, &usage.Model, &usage.ActualModel, &usage.TariffVersion, &usage.Outcome, &known, &usage.Disposition, &usage.InputTokens, &usage.CachedTokens, &usage.OutputTokens, &usage.ThinkingTokens, &usage.TotalTokens, &usage.ChargeUnits, &usage.CreatedAt); err != nil {
			return nil, err
		}
		usage.UsageKnown = known != 0
		out = append(out, usage)
	}
	return out, rows.Err()
}
