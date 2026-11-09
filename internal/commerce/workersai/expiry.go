package workersai

import (
	"context"
	"log/slog"
	"time"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// UnknownCallTimeout is how long an attempt may stay unsettled. Inference
// gives up on a Workers AI request after four minutes, so an attempt older
// than this was interrupted (a restart or a lost connection) and will never be
// settled by its caller.
const UnknownCallTimeout = 10 * time.Minute

// ExpireUnknown settles interrupted attempts as failed. Their response is lost
// either way, and an unsettled attempt would otherwise block its job forever.
// The customer is not charged for them; Cloudflare may have been.
func (l *Ledger) ExpireUnknown(ctx context.Context) (int, error) {
	cutoff := l.now().Add(-UnknownCallTimeout).UnixMilli()
	rows, err := l.db.QueryContext(ctx, "SELECT id FROM workers_ai_calls WHERE outcome='unknown' AND reserved_at<$1 ORDER BY reserved_at LIMIT 100", cutoff)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for i, id := range ids {
		if err := l.Settle(ctx, id, "failed", api.UsageReport{}); err != nil {
			return i, err
		}
		telemetry.Event(ctx, "workers_ai.unknown_expired")
	}
	return len(ids), nil
}

// RunExpiry expires interrupted attempts every minute until ctx ends.
func (l *Ledger) RunExpiry(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		check, cancel := context.WithTimeout(ctx, 30*time.Second)
		if n, err := l.ExpireUnknown(check); err != nil && ctx.Err() == nil {
			slog.ErrorContext(check, "expiring interrupted Workers AI calls failed", "error", err)
		} else if n > 0 {
			slog.WarnContext(check, "expired interrupted Workers AI calls", "count", n)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
