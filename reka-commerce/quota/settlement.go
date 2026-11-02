package quota

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	_ "time/tzdata"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/pricing"
	provider "github.com/aleemkin/reka-contracts/invocation"
	telemetry "github.com/aleemkin/reka-platform/transport"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func (ledger *Ledger) Settle(ctx context.Context, id, outcome string, response *provider.GenerateResponse) (err error) {
	ctx, finish := telemetry.Start(ctx, "llm.usage.settle")
	defer func() { finish(err) }()
	if outcome != "success" && outcome != "failed" {
		return errors.New("invalid settlement outcome")
	}
	if response == nil {
		response = &provider.GenerateResponse{}
	}
	validUsage := false
	if response.UsageKnown {
		_, validationErr := pricing.Price(commerce.RateCard{}, commerce.UsageReport{Known: true, InputTokens: int64(response.PromptTokens), CachedTokens: int64(response.CachedTokens), OutputTokens: int64(response.CandidateTokens), ThinkingTokens: int64(response.ThinkingTokens), TotalTokens: int64(response.TotalTokens)})
		validUsage = validationErr == nil
		if !validUsage {
			telemetry.Event(ctx, "llm.invalid_usage")
		}
	}
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	query := "SELECT project,model,reserved_at,reserved_tokens,reserved_input_tokens,outcome,usage_known,input_tokens,output_tokens,cached_tokens,thinking_tokens,total_tokens FROM llm_upstream_invocations WHERE id=? FOR UPDATE"
	var project, model, existing string
	var at, reserved, reservedInput int64
	var known int
	var previous provider.GenerateResponse
	if err = tx.QueryRowContext(ctx, ledger.bind(query), id).Scan(&project, &model, &at, &reserved, &reservedInput, &existing, &known, &previous.PromptTokens, &previous.CandidateTokens, &previous.CachedTokens, &previous.ThinkingTokens, &previous.TotalTokens); err != nil {
		return err
	}
	if existing != "unknown" {
		if existing != outcome {
			return errors.New("invocation settlement conflict")
		}
		if known != 0 {
			if !response.UsageKnown || previous.PromptTokens != response.PromptTokens || previous.CandidateTokens != response.CandidateTokens || previous.CachedTokens != response.CachedTokens || previous.ThinkingTokens != response.ThinkingTokens || previous.TotalTokens != response.TotalTokens {
				return commerce.ErrConflict
			}
			return tx.Commit()
		}
		if !response.UsageKnown {
			return tx.Commit()
		}
	}
	_, err = tx.ExecContext(ctx, ledger.bind("UPDATE llm_upstream_invocations SET settled_at=?,outcome=?,actual_model=?,input_tokens=?,output_tokens=?,cached_tokens=?,thinking_tokens=?,total_tokens=?,usage_known=? WHERE id=?"), time.Now().UnixMilli(), outcome, response.ModelName, response.PromptTokens, response.CandidateTokens, response.CachedTokens, response.ThinkingTokens, response.TotalTokens, boolInt(response.UsageKnown), id)
	if err != nil {
		return err
	}
	// Only reconcile a known successful usage report. Unknown or failed calls
	// retain conservative reservations, and settlement never modifies new windows.
	if outcome == "success" && validUsage {
		actualTotal := response.TotalTokens
		if actualTotal == 0 {
			actualTotal = response.PromptTokens + response.CandidateTokens + response.ThinkingTokens
		}
		deltaInput := int64(response.PromptTokens) - reservedInput
		deltaTotal := int64(actualTotal) - reserved
		pacific, err := time.LoadLocation("America/Los_Angeles")
		if err != nil {
			return err
		}
		started := time.UnixMilli(at)
		local := started.In(pacific)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, pacific).UnixMilli()
		_, err = tx.ExecContext(ctx, ledger.bind("UPDATE llm_project_quota SET minute_tokens=CASE WHEN minute_at=? THEN CASE WHEN minute_tokens+?<0 THEN 0 ELSE minute_tokens+? END ELSE minute_tokens END,day_tokens=CASE WHEN day_at=? THEN CASE WHEN day_tokens+?<0 THEN 0 ELSE day_tokens+? END ELSE day_tokens END WHERE project=? AND model=?"), started.Truncate(time.Minute).UnixMilli(), deltaInput, deltaInput, day, deltaTotal, deltaTotal, project, model)
		if err != nil {
			return err
		}
	}
	if ledger.commerce != nil {
		checkpoint, err := json.Marshal(response)
		if err != nil {
			return err
		}
		if err = ledger.commerce.SettleInvocationTx(ctx, tx, id, outcome, commerce.UsageReport{Known: response.UsageKnown, InputTokens: int64(response.PromptTokens), CachedTokens: int64(response.CachedTokens), OutputTokens: int64(response.CandidateTokens), ThinkingTokens: int64(response.ThinkingTokens), TotalTokens: int64(response.TotalTokens), ActualModel: response.ModelName, Response: checkpoint}); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, ledger.bind("UPDATE llm_upstream_invocations SET billing_disposition=(SELECT billing_disposition FROM commerce_invocations WHERE id=?) WHERE id=?"), id, id); err != nil {
			return err
		}
	} else if outcome == "success" && response.UsageKnown && !validUsage {
		if _, err = tx.ExecContext(ctx, ledger.bind("UPDATE llm_upstream_invocations SET billing_disposition='invalid_usage' WHERE id=?"), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
