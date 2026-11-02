package telemetry

import (
	"context"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var audioGauge, _ = meter.Int64Gauge("reka.asr.capacity")
var providerTokens, _ = meter.Int64Counter("reka.provider.tokens", metric.WithUnit("{token}"))

func Audio(ctx context.Context, active, limit int64) {
	audioGauge.Record(ctx, active, metric.WithAttributes(attribute.String("state", "active")))
	audioGauge.Record(ctx, limit, metric.WithAttributes(attribute.String("state", "limit")))
}
func Tokens(ctx context.Context, model string, input, output, thinking, cached int) {
	for category, value := range map[string]int{"input": input, "output": output, "thinking": thinking, "cached": cached} {
		if value > 0 {
			providerTokens.Add(ctx, int64(value), metric.WithAttributes(attribute.String("model", model), attribute.String("category", category)))
		}
	}
}
