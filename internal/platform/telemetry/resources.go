package telemetry

import (
	"context"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var audioGauge, _ = meter.Int64Gauge("reka.asr.capacity")
var workersAINeurons, _ = meter.Int64Counter("reka.workers_ai.neurons", metric.WithUnit("{neuron}"))

func Audio(ctx context.Context, active, limit int64) {
	audioGauge.Record(ctx, active, metric.WithAttributes(attribute.String("state", "active")))
	audioGauge.Record(ctx, limit, metric.WithAttributes(attribute.String("state", "limit")))
}

// Neurons records Workers AI usage by task and model.
func Neurons(ctx context.Context, task, model string, neurons int64) {
	if neurons > 0 {
		workersAINeurons.Add(ctx, neurons, metric.WithAttributes(attribute.String("task", task), attribute.String("model", model)))
	}
}
