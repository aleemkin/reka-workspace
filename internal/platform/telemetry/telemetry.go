// Package telemetry provides bounded, content-free instrumentation and UDS OTLP export.
package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

type Config struct{ ServiceName, Version, Socket, LogPath string }
type Provider struct {
	traces  *sdktrace.TracerProvider
	metrics *sdkmetric.MeterProvider
	log     *rotatingLog
	Logger  *slog.Logger
}

var meter = otel.Meter("reka")
var duration, _ = meter.Float64Histogram("reka.operation.duration", metric.WithUnit("s"))
var outcomes, _ = meter.Int64Counter("reka.operation.count")
var events, _ = meter.Int64Counter("reka.event.count")
var depth, _ = meter.Int64Gauge("reka.queue.depth")
var age, _ = meter.Float64Gauge("reka.queue.oldest_age", metric.WithUnit("s"))

func Init(ctx context.Context, c Config, logger *slog.Logger) (*Provider, error) {
	p := &Provider{}
	var output io.Writer = os.Stderr
	if c.LogPath != "" {
		log, err := newRotatingLog(c.LogPath)
		if err != nil {
			return nil, err
		}
		p.log = log
		output = io.MultiWriter(output, log)
	}
	if logger == nil || c.LogPath != "" {
		logger = slog.New(slog.NewJSONHandler(output, nil))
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
	if c.Socket == "" {
		return p, nil
	}
	socket := strings.TrimPrefix(c.Socket, "unix://")
	if !filepath.IsAbs(socket) || strings.Contains(socket, "://") {
		p.CloseLogs()
		return nil, errors.New("telemetry requires an absolute UNIX socket path")
	}
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}, MaxIdleConns: 2, MaxConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("telemetry redirects disabled") }}
	tx, err := otlptracehttp.New(ctx, otlptracehttp.WithHTTPClient(client), otlptracehttp.WithEndpointURL("http://unix/v1/traces"))
	if err != nil {
		p.CloseLogs()
		return nil, err
	}
	var reader sdkmetric.Reader
	if os.Getenv("OTEL_METRICS_EXPORTER") != "none" {
		mx, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithHTTPClient(client), otlpmetrichttp.WithEndpointURL("http://unix/v1/metrics"))
		if err != nil {
			_ = tx.Shutdown(ctx)
			p.CloseLogs()
			return nil, err
		}
		reader = sdkmetric.NewPeriodicReader(mx, sdkmetric.WithInterval(10*time.Second), sdkmetric.WithTimeout(2*time.Second))
	}
	// SDK observability exposes nonblocking span queue drops and occupancy.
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
	p.CloseLogs()
	return errors.Join(errs...)
}
func (p *Provider) CloseLogs() {
	if p.log != nil {
		_ = p.log.Close()
	}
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
	if len(parts) >= 5 && parts[1] == "api" && parts[2] == "v1" {
		parts[4] = "{id}"
		route := strings.Join(parts, "/")
		switch route {
		case "/api/v1/vaults/{id}", "/api/v1/vaults/{id}/settings", "/api/v1/vaults/{id}/sync/manifest", "/api/v1/vaults/{id}/sync/notes", "/api/v1/vaults/{id}/notes", "/api/v1/vaults/{id}/notes/rename", "/api/v1/vaults/{id}/practice/start", "/api/v1/vaults/{id}/practice/next", "/api/v1/vaults/{id}/practice/history", "/api/v1/vaults/{id}/practice/summary", "/api/v1/vaults/{id}/practice/finish", "/api/v1/vaults/{id}/analytics", "/api/v1/notes/{id}", "/api/v1/attempts/{id}/audio", "/api/v1/attempts/{id}/status", "/api/v1/attempts/{id}/evaluation", "/api/v1/evaluations/{id}/flag":
			return route
		}
	}

	switch r.URL.Path {
	case "/healthz", "/api/v1/health", "/api/v1/audio/transcribe", "/api/v1/audio/health", "/api/v1/auth/exchange", "/api/v1/auth/google/login", "/api/v1/auth/google/callback", "/api/v1/auth/me", "/api/v1/auth/tokens", "/v1/complete", "/v1/extract", "/v1/generate", "/v1/judge":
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

type rotatingLog struct {
	mu   sync.Mutex
	path string
	file *os.File
	size int64
}

func newRotatingLog(path string) (*rotatingLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return nil, err
	}
	r := &rotatingLog{path: path}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}
func (r *rotatingLog) open() error {
	f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0640)
	if err != nil {
		return err
	}
	stat, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.file = f
	r.size = stat.Size()
	return nil
}
func (r *rotatingLog) Write(p []byte) (int, error) {
	originalLength := len(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(p) > 1<<20 {
		p = []byte("{\"level\":\"WARN\",\"msg\":\"oversized log record omitted\"}\n")
	}
	if r.size+int64(len(p)) > 10<<20 {
		if err := r.file.Close(); err != nil {
			return 0, err
		}
		for i := 3; i >= 1; i-- {
			_ = os.Rename(fmt.Sprintf("%s.%d", r.path, i), fmt.Sprintf("%s.%d", r.path, i+1))
		}
		_ = os.Rename(r.path, r.path+".1")
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	n, err := r.file.Write(p)
	r.size += int64(n)
	if err == nil {
		return originalLength, nil
	}
	return n, err
}
func (r *rotatingLog) Close() error { r.mu.Lock(); defer r.mu.Unlock(); return r.file.Close() }
