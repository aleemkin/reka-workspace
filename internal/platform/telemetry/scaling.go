package telemetry

import (
	"context"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var scalingDemand, _ = meter.Int64Gauge("reka.scaling.demand")
var scalingHeadroom, _ = meter.Int64Gauge("reka.scaling.headroom")
var blockedDepth, _ = meter.Int64Gauge("reka.queue.blocked.depth")

func Scaling(ctx context.Context, demand, headroom, billing, future int64) {
	scalingDemand.Record(ctx, demand)
	scalingHeadroom.Record(ctx, headroom)
	blockedDepth.Record(ctx, billing, metric.WithAttributes(attribute.String("reason", "billing")))
	blockedDepth.Record(ctx, future, metric.WithAttributes(attribute.String("reason", "future")))
}
