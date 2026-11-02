package commerce

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func (engine *Engine) PublishRate(ctx context.Context, rate RateCard) error {

	if strings.TrimSpace(rate.Version) == "" || strings.TrimSpace(rate.Model) == "" || len(rate.Version) > 200 || len(rate.Model) > 200 || rate.InputPaisePerMillion < 0 || rate.CachedPaisePerMillion < 0 || rate.OutputPaisePerMillion < 0 || rate.CachedPaisePerMillion > rate.InputPaisePerMillion {
		return errors.New("invalid rate card")
	}
	if rate.InputPaisePerMillion == 0 && rate.OutputPaisePerMillion == 0 {
		return errors.New("paid rate card must have a positive price")
	}
	if _, err := Estimate(rate, int64(engine.cfg.InputTokenLimit), 65536); err != nil {
		return err
	}
	if rate.CreatedAt == 0 {
		rate.CreatedAt = time.Now().UnixMilli()
	}
	return engine.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_rates(version,model,input_rate,cached_rate,output_rate,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(version) DO NOTHING"), rate.Version, rate.Model, rate.InputPaisePerMillion, rate.CachedPaisePerMillion, rate.OutputPaisePerMillion, rate.CreatedAt)
		if err != nil {
			return err
		}
		existing, err := engine.rate(ctx, tx, rate.Version, "")
		if err != nil {
			return err
		}
		if existing.Model != rate.Model || existing.InputPaisePerMillion != rate.InputPaisePerMillion || existing.CachedPaisePerMillion != rate.CachedPaisePerMillion || existing.OutputPaisePerMillion != rate.OutputPaisePerMillion {
			return ErrConflict
		}
		return nil
	})
}
func (engine *Engine) rate(ctx context.Context, db DBTX, version, model string) (RateCard, error) {
	var rate RateCard
	q := "SELECT version,model,input_rate,cached_rate,output_rate,created_at FROM commerce_rates WHERE version=?"
	args := []any{version}
	if version == "" {
		q = "SELECT version,model,input_rate,cached_rate,output_rate,created_at FROM commerce_rates WHERE model=? ORDER BY created_at DESC,version DESC LIMIT 1"
		args = []any{model}
	}
	err := db.QueryRowContext(ctx, engine.Bind(q), args...).Scan(&rate.Version, &rate.Model, &rate.InputPaisePerMillion, &rate.CachedPaisePerMillion, &rate.OutputPaisePerMillion, &rate.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return rate, err
}
func (engine *Engine) ResolveRate(ctx context.Context, model string) (RateCard, error) {

	return engine.rate(ctx, engine.db, "", model)
}
func (engine *Engine) GetRate(ctx context.Context, version string) (RateCard, error) {

	return engine.rate(ctx, engine.db, version, "")
}
func (engine *Engine) ListRates(ctx context.Context) ([]RateCard, error) {

	rows, err := engine.db.QueryContext(ctx, "SELECT version,model,input_rate,cached_rate,output_rate,created_at FROM commerce_rates ORDER BY model,created_at DESC,version DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []RateCard{}
	for rows.Next() {
		var rate RateCard
		if err := rows.Scan(&rate.Version, &rate.Model, &rate.InputPaisePerMillion, &rate.CachedPaisePerMillion, &rate.OutputPaisePerMillion, &rate.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, rate)
	}
	return result, rows.Err()
}

// One paise/million tokens is exactly one ledger unit/token.
func Estimate(rate RateCard, input, maxOutput int64) (int64, error) {
	a, err := safeMul(input, rate.InputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	b, err := safeMul(maxOutput, rate.OutputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	return safeAdd(a, b)
}
func Price(rate RateCard, usage UsageReport) (int64, error) {
	if !usage.Known {
		return 0, ErrInvalidUsage
	}
	if usage.InputTokens < 0 || usage.CachedTokens < 0 || usage.CachedTokens > usage.InputTokens || usage.OutputTokens < 0 || usage.ThinkingTokens < 0 || usage.TotalTokens < 0 {
		return 0, ErrInvalidUsage
	}
	output, err := safeAdd(usage.OutputTokens, usage.ThinkingTokens)
	if err != nil {
		return 0, ErrInvalidUsage
	}
	expected, err := safeAdd(usage.InputTokens, output)
	if err != nil || usage.TotalTokens != expected {
		return 0, ErrInvalidUsage
	}
	a, err := safeMul(usage.InputTokens-usage.CachedTokens, rate.InputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	b, err := safeMul(usage.CachedTokens, rate.CachedPaisePerMillion)
	if err != nil {
		return 0, err
	}
	c, err := safeMul(output, rate.OutputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	a, err = safeAdd(a, b)
	if err != nil {
		return 0, err
	}
	return safeAdd(a, c)
}
