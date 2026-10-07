package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type Config struct{ ServiceName, Version, Endpoint string }
type Provider struct {
	traces  *sdktrace.TracerProvider
	metrics *sdkmetric.MeterProvider
	Logger  *slog.Logger
}

var meter = otel.Meter("reka")
var duration, _ = meter.Float64Histogram("reka.operation.duration", metric.WithUnit("s"))
var outcomes, _ = meter.Int64Counter("reka.operation.count")
var events, _ = meter.Int64Counter("reka.event.count")
var depth, _ = meter.Int64Gauge("reka.queue.depth")
var age, _ = meter.Float64Gauge("reka.queue.oldest_age", metric.WithUnit("s"))
var noteSyncBacklog, _ = meter.Int64Histogram("reka.notes.sync.pending")
var feedbackLatency, _ = meter.Float64Histogram("reka.practice.feedback.latency", metric.WithUnit("s"))

func Init(ctx context.Context, c Config, logger *slog.Logger) (*Provider, error) {
	p := &Provider{}
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	instance := os.Getenv("SERVICE_INSTANCE_ID")
	if instance == "" {
		host, _ := os.Hostname()
		var nonce [8]byte
		_, _ = rand.Read(nonce[:])
		instance = fmt.Sprintf("%s-%d-%s", host, os.Getpid(), hex.EncodeToString(nonce[:]))
	}
	if len(instance) > 256 {
		instance = instance[:256]
	}
	p.Logger = slog.New(traceHandler{Handler: logger.With("service", c.ServiceName, "instance_id", instance).Handler()})
	otel.SetTextMapPropagator(propagation.TraceContext{})
	if c.Endpoint == "" {
		c.Endpoint = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	}
	if c.Endpoint == "" {
		return p, nil
	}
	endpoint, err := url.Parse(c.Endpoint)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, errors.New("OTLP endpoint must be an HTTP(S) origin/path without credentials or query")
	}
	base := strings.TrimRight(c.Endpoint, "/")
	client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("telemetry redirects disabled") }}
	tx, err := otlptracehttp.New(ctx, otlptracehttp.WithHTTPClient(client), otlptracehttp.WithEndpointURL(base+"/v1/traces"))
	if err != nil {
		return nil, err
	}
	var reader sdkmetric.Reader
	if os.Getenv("OTEL_METRICS_EXPORTER") != "none" {
		mx, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithHTTPClient(client), otlpmetrichttp.WithEndpointURL(base+"/v1/metrics"))
		if err != nil {
			_ = tx.Shutdown(ctx)
			return nil, err
		}
		reader = sdkmetric.NewPeriodicReader(mx, sdkmetric.WithInterval(10*time.Second), sdkmetric.WithTimeout(2*time.Second))
	}
	if os.Getenv("OTEL_GO_X_OBSERVABILITY") == "" {
		_ = os.Setenv("OTEL_GO_X_OBSERVABILITY", "true")
	}
	res := resource.NewWithAttributes("", attribute.String("service.name", c.ServiceName), attribute.String("service.version", c.Version), attribute.String("service.instance.id", instance))
	options := []sdkmetric.Option{sdkmetric.WithResource(res), sdkmetric.WithView(sdkmetric.NewView(
		sdkmetric.Instrument{Name: "reka.operation.duration"},
		sdkmetric.Stream{Aggregation: sdkmetric.AggregationExplicitBucketHistogram{
			Boundaries: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 240},
		}},
	))}
	if reader != nil {
		options = append(options, sdkmetric.WithReader(reader))
	}
	p.metrics = sdkmetric.NewMeterProvider(options...)
	otel.SetMeterProvider(p.metrics)
	exportFailures, _ := p.metrics.Meter("reka.telemetry").Int64Counter("reka.telemetry.export_failures")
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) { exportFailures.Add(context.Background(), 1); p.Logger.Warn("telemetry export failed") }))
	p.traces = sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithBatcher(tx, sdktrace.WithMaxQueueSize(2048), sdktrace.WithMaxExportBatchSize(256), sdktrace.WithExportTimeout(2*time.Second)))
	otel.SetTracerProvider(p.traces)

	return p, nil
}
func (p *Provider) Shutdown(ctx context.Context) error {
	var errs []error
	if p.traces != nil {
		errs = append(errs, p.traces.Shutdown(ctx))
	}
	if p.metrics != nil {
		errs = append(errs, p.metrics.Shutdown(ctx))
	}
	return errors.Join(errs...)
}
func Start(ctx context.Context, name string) (context.Context, func(error)) {
	started := time.Now()
	ctx, span := otel.Tracer("reka").Start(ctx, name)
	return ctx, func(err error) {
		result := "ok"
		if err != nil {
			result = "error"
			span.SetStatus(codes.Error, "operation failed")
		}
		options := metric.WithAttributes(attribute.String("operation", name), attribute.String("outcome", result))
		duration.Record(ctx, time.Since(started).Seconds(), options)
		outcomes.Add(ctx, 1, options)
		span.End()
	}
}
func Event(ctx context.Context, kind string) {
	events.Add(ctx, 1, metric.WithAttributes(attribute.String("event", kind)))
	slog.InfoContext(ctx, "operation event", "event", kind)
}
func Queue(ctx context.Context, priority string, count int64, oldest float64) {
	attrs := metric.WithAttributes(attribute.String("priority", priority))
	depth.Record(ctx, count, attrs)
	age.Record(ctx, oldest, attrs)
}
func NoteSyncBacklog(ctx context.Context, pending int) {
	noteSyncBacklog.Record(ctx, int64(pending))
}

func FeedbackLatency(ctx context.Context, elapsed time.Duration) {
	feedbackLatency.Record(ctx, max(0, elapsed.Seconds()))
}

func HTTP(next http.Handler) http.Handler {
	return otelhttp.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		label := "ok"
		if rec.status >= 400 {
			label = "error"
		}
		opts := metric.WithAttributes(attribute.String("operation", "http"), attribute.String("route", safeRoute(r)), attribute.String("outcome", label))
		duration.Record(r.Context(), time.Since(started).Seconds(), opts)
		outcomes.Add(r.Context(), 1, opts)
	}), "http.server", otelhttp.WithFilter(func(r *http.Request) bool { return r.URL.Path != "/api/v1/auth/google/callback" }), otelhttp.WithSpanNameFormatter(func(string, *http.Request) string { return "http.server" }))
}

func safeRoute(r *http.Request) string {
	if r.Pattern != "" {
		return r.Pattern
	}
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) >= 6 && parts[1] == "api" && parts[2] == "v1" && parts[3] == "vaults" && parts[5] == "sync" {
		return "/api/v1/vaults/{id}/sync/{path...}"
	}
	if len(parts) >= 5 && parts[1] == "api" && parts[2] == "v1" {
		parts[4] = "{id}"
		route := strings.Join(parts, "/")
		switch route {
		case "/api/v1/vaults/{id}", "/api/v1/vaults/{id}/settings", "/api/v1/vaults/{id}/sync", "/api/v1/vaults/{id}/notes", "/api/v1/vaults/{id}/practice/acquire", "/api/v1/vaults/{id}/practice/pending", "/api/v1/vaults/{id}/practice/{attempt}/skip", "/api/v1/vaults/{id}/practice/history", "/api/v1/vaults/{id}/practice/summary", "/api/v1/vaults/{id}/analytics", "/api/v1/notes/{id}", "/api/v1/attempts/{id}/recording", "/api/v1/attempts/{id}/recording/confirm", "/api/v1/attempts/{id}/recording/retry", "/api/v1/attempts/{id}/status", "/api/v1/attempts/{id}/evaluation", "/api/v1/evaluations/{id}/flag":
			return route
		}
	}

	switch r.URL.Path {
	case "/healthz", "/api/v1/health", "/api/v1/auth/exchange", "/api/v1/auth/google/login", "/api/v1/auth/google/callback", "/api/v1/auth/me", "/api/v1/auth/tokens", "/v1/complete", "/v1/extract", "/v1/generate", "/v1/judge":
		return r.URL.Path
	}
	return "unmatched"
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusWriter) Flush()                      { _ = http.NewResponseController(w.ResponseWriter).Flush() }

type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	sc := trace.SpanContextFromContext(ctx)
	if sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}
func (h traceHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return traceHandler{Handler: h.Handler.WithAttrs(a)}
}
func (h traceHandler) WithGroup(g string) slog.Handler {
	return traceHandler{Handler: h.Handler.WithGroup(g)}
}
