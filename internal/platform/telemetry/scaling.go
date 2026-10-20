package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var scalingDemand, _ = meter.Int64Gauge("reka.scaling.demand")
var scalingHeadroom, _ = meter.Int64Gauge("reka.scaling.headroom")
var blockedDepth, _ = meter.Int64Gauge("reka.queue.blocked.depth")

func Scaling(ctx context.Context, demand, headroom, blocked, future int64) {
	scalingDemand.Record(ctx, demand)
	scalingHeadroom.Record(ctx, headroom)
	blockedDepth.Record(ctx, blocked, metric.WithAttributes(attribute.String("reason", "chatgpt")))
	blockedDepth.Record(ctx, future, metric.WithAttributes(attribute.String("reason", "future")))
}
