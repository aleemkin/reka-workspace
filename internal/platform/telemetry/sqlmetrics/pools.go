// Package sqlmetrics records database pool metrics for SQL-owning services.
package sqlmetrics

import (
	"context"
	"database/sql"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var meter = otel.Meter("reka")
var poolGauge, _ = meter.Int64Gauge("reka.db.pool")
var waitGauge, _ = meter.Float64Gauge("reka.db.pool.wait", metric.WithUnit("s"))

func DBPool(ctx context.Context, name string, stats sql.DBStats) {
	for state, value := range map[string]int64{"open": int64(stats.OpenConnections), "in_use": int64(stats.InUse), "idle": int64(stats.Idle), "wait_count": stats.WaitCount} {
		poolGauge.Record(ctx, value, metric.WithAttributes(attribute.String("pool", name), attribute.String("state", state)))
	}
	waitGauge.Record(ctx, stats.WaitDuration.Seconds(), metric.WithAttributes(attribute.String("pool", name)))
}
