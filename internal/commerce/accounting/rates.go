package accounting

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// PublishRate appends an immutable rate card. Republishing identical values is a no-op.
func (engine *Engine) PublishRate(ctx context.Context, rate RateCard) error {
	if strings.TrimSpace(rate.Version) == "" || len(rate.Version) > 200 || rate.PaisePerMillionNeurons <= 0 {
		return errors.New("invalid rate card")
	}
	if rate.CreatedAt == 0 {
		rate.CreatedAt = time.Now().UnixMilli()
	}
	return engine.withTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, engine.Bind("INSERT INTO commerce_rates(version,paise_per_million_neurons,created_at) VALUES(?,?,?) ON CONFLICT(version) DO NOTHING"), rate.Version, rate.PaisePerMillionNeurons, rate.CreatedAt)
		if err != nil {
			return err
		}
		existing, err := engine.rate(ctx, tx, rate.Version)
		if err != nil {
			return err
		}
		if existing.PaisePerMillionNeurons != rate.PaisePerMillionNeurons {
			return ErrConflict
		}
		return nil
	})
}

// rate returns a specific version, or the latest published rate when version is empty.
func (engine *Engine) rate(ctx context.Context, db DBTX, version string) (RateCard, error) {
	var rate RateCard
	q := "SELECT version,paise_per_million_neurons,created_at FROM commerce_rates WHERE version=?"
	args := []any{version}
	if version == "" {
		q = "SELECT version,paise_per_million_neurons,created_at FROM commerce_rates ORDER BY created_at DESC,version DESC LIMIT 1"
		args = nil
	}
	err := db.QueryRowContext(ctx, engine.Bind(q), args...).Scan(&rate.Version, &rate.PaisePerMillionNeurons, &rate.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return rate, err
}

// ResolveRate returns the current rate card, which new work snapshots at enqueue.
func (engine *Engine) ResolveRate(ctx context.Context) (RateCard, error) {
	return engine.rate(ctx, engine.db, "")
}

func (engine *Engine) GetRate(ctx context.Context, version string) (RateCard, error) {
	return engine.rate(ctx, engine.db, version)
}

func (engine *Engine) ListRates(ctx context.Context) ([]RateCard, error) {
	rows, err := engine.db.QueryContext(ctx, "SELECT version,paise_per_million_neurons,created_at FROM commerce_rates ORDER BY created_at DESC,version DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []RateCard{}
	for rows.Next() {
		var rate RateCard
		if err := rows.Scan(&rate.Version, &rate.PaisePerMillionNeurons, &rate.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, rate)
	}
	return result, rows.Err()
}
