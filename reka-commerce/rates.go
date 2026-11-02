package commerce

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func (e *Engine) PublishRate(ctx context.Context, r RateCard) error {

	if strings.TrimSpace(r.Version) == "" || strings.TrimSpace(r.Model) == "" || len(r.Version) > 200 || len(r.Model) > 200 || r.InputPaisePerMillion < 0 || r.CachedPaisePerMillion < 0 || r.OutputPaisePerMillion < 0 || r.CachedPaisePerMillion > r.InputPaisePerMillion {
		return errors.New("invalid rate card")
	}
	if r.InputPaisePerMillion == 0 && r.OutputPaisePerMillion == 0 {
		return errors.New("paid rate card must have a positive price")
	}
	if _, err := Estimate(r, int64(e.cfg.InputTokenLimit), 65536); err != nil {
		return err
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = time.Now().UnixMilli()
	}
	return e.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, e.Bind("INSERT INTO commerce_rates(version,model,input_rate,cached_rate,output_rate,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(version) DO NOTHING"), r.Version, r.Model, r.InputPaisePerMillion, r.CachedPaisePerMillion, r.OutputPaisePerMillion, r.CreatedAt)
		if err != nil {
			return err
		}
		existing, err := e.rate(ctx, tx, r.Version, "")
		if err != nil {
			return err
		}
		if existing.Model != r.Model || existing.InputPaisePerMillion != r.InputPaisePerMillion || existing.CachedPaisePerMillion != r.CachedPaisePerMillion || existing.OutputPaisePerMillion != r.OutputPaisePerMillion {
			return ErrConflict
		}
		return nil
	})
}
func (e *Engine) rate(ctx context.Context, db DBTX, version, model string) (RateCard, error) {
	var r RateCard
	q := "SELECT version,model,input_rate,cached_rate,output_rate,created_at FROM commerce_rates WHERE version=?"
	args := []any{version}
	if version == "" {
		q = "SELECT version,model,input_rate,cached_rate,output_rate,created_at FROM commerce_rates WHERE model=? ORDER BY created_at DESC,version DESC LIMIT 1"
		args = []any{model}
	}
	err := db.QueryRowContext(ctx, e.Bind(q), args...).Scan(&r.Version, &r.Model, &r.InputPaisePerMillion, &r.CachedPaisePerMillion, &r.OutputPaisePerMillion, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return r, err
}
func (e *Engine) ResolveRate(ctx context.Context, model string) (RateCard, error) {

	return e.rate(ctx, e.db, "", model)
}
func (e *Engine) GetRate(ctx context.Context, version string) (RateCard, error) {

	return e.rate(ctx, e.db, version, "")
}
func (e *Engine) ListRates(ctx context.Context) ([]RateCard, error) {

	rows, err := e.db.QueryContext(ctx, "SELECT version,model,input_rate,cached_rate,output_rate,created_at FROM commerce_rates ORDER BY model,created_at DESC,version DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []RateCard{}
	for rows.Next() {
		var r RateCard
		if err := rows.Scan(&r.Version, &r.Model, &r.InputPaisePerMillion, &r.CachedPaisePerMillion, &r.OutputPaisePerMillion, &r.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// One paise/million tokens is exactly one ledger unit/token.
func Estimate(r RateCard, input, maxOutput int64) (int64, error) {
	a, err := safeMul(input, r.InputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	b, err := safeMul(maxOutput, r.OutputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	return safeAdd(a, b)
}
func Price(r RateCard, u UsageReport) (int64, error) {
	if !u.Known {
		return 0, ErrInvalidUsage
	}
	if u.InputTokens < 0 || u.CachedTokens < 0 || u.CachedTokens > u.InputTokens || u.OutputTokens < 0 || u.ThinkingTokens < 0 || u.TotalTokens < 0 {
		return 0, ErrInvalidUsage
	}
	output, err := safeAdd(u.OutputTokens, u.ThinkingTokens)
	if err != nil {
		return 0, ErrInvalidUsage
	}
	expected, err := safeAdd(u.InputTokens, output)
	if err != nil || u.TotalTokens != expected {
		return 0, ErrInvalidUsage
	}
	a, err := safeMul(u.InputTokens-u.CachedTokens, r.InputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	b, err := safeMul(u.CachedTokens, r.CachedPaisePerMillion)
	if err != nil {
		return 0, err
	}
	c, err := safeMul(output, r.OutputPaisePerMillion)
	if err != nil {
		return 0, err
	}
	a, err = safeAdd(a, b)
	if err != nil {
		return 0, err
	}
	return safeAdd(a, c)
}
