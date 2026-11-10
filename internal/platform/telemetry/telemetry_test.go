package telemetry

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/metric"
	collectormetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/protobuf/proto"
)

func TestUDSExportAndTraceLogs(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "otel.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	signals := map[string]int{}
	var subsecondLatency bool
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		signals[r.URL.Path]++
		if r.URL.Path == "/v1/metrics" {
			var request collectormetrics.ExportMetricsServiceRequest
			if err := proto.Unmarshal(body, &request); err != nil {
				t.Error(err)
			}
			for _, resource := range request.ResourceMetrics {
				for _, scope := range resource.ScopeMetrics {
					for _, metric := range scope.Metrics {
						if metric.Name != "reka.operation.duration" || metric.Unit != "s" {
							continue
						}
						for _, point := range metric.GetHistogram().GetDataPoints() {
							for _, bound := range point.ExplicitBounds {
								if bound > 0 && bound <= .1 {
									subsecondLatency = true
								}
							}
						}
					}
				}
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(200)
	})}
	go server.Serve(listener)
	defer server.Close()
	var logs bytes.Buffer
	provider, err := Init(context.Background(), Config{ServiceName: "test", Socket: socket}, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, end := Start(context.Background(), "test.operation")
	// Other tests replace the global provider; record on this provider directly.
	latency, err := provider.metrics.Meter("reka").Float64Histogram("reka.operation.duration", metric.WithUnit("s"))
	if err != nil {
		t.Fatal(err)
	}
	latency.Record(ctx, .025)
	provider.Logger.InfoContext(ctx, "completed")
	end(nil)
	deadline, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := provider.Shutdown(deadline); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if signals["/v1/traces"] == 0 || signals["/v1/metrics"] == 0 {
		t.Fatalf("missing signals: %v", signals)
	}
	if !subsecondLatency {
		t.Fatal("latency histogram cannot distinguish fast HTTP operations")
	}
	if !strings.Contains(logs.String(), "trace_id") || !strings.Contains(logs.String(), "span_id") {
		t.Fatal("missing trace correlation")
	}
}
func TestSafeRoutesAndNoTokenQuery(t *testing.T) {
	for _, path := range []string{"/api/v1/vaults/id/arbitrary-secret", "/unknown-secret"} {
		if got := safeRoute(httptest.NewRequest("GET", path, nil)); got != "unmatched" {
			t.Fatalf("unsafe label %q", got)
		}
	}
	if _, err := Init(context.Background(), Config{Socket: "http://localhost:4318"}, nil); err == nil {
		t.Fatal("accepted TCP telemetry target")
	}
}
func TestCollectorOutageDoesNotBlockRequest(t *testing.T) {
	provider, err := Init(context.Background(), Config{ServiceName: "test", Socket: filepath.Join(t.TempDir(), "missing.sock")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	ctx, end := Start(context.Background(), "test.operation")
	Event(ctx, "test")
	end(nil)
	if time.Since(start) > time.Second {
		t.Fatal("request blocked by collector outage")
	}
	deadline, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_ = provider.Shutdown(deadline)
}

func TestExporterFailureAndQueueDropsAreObservable(t *testing.T) {
	t.Setenv("OTEL_GO_X_OBSERVABILITY", "true")
	socket := filepath.Join(t.TempDir(), "otel.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	blocked, release := make(chan struct{}), make(chan struct{})
	var entered, released sync.Once
	defer released.Do(func() { close(release) })
	var mu sync.Mutex
	var dropped, failures int64
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/traces" {
			entered.Do(func() { close(blocked) })
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			w.WriteHeader(http.StatusBadRequest) // No retry; an exporter failure must be counted.
			return
		}
		body, _ := io.ReadAll(r.Body)
		var request collectormetrics.ExportMetricsServiceRequest
		if err := proto.Unmarshal(body, &request); err != nil {
			t.Errorf("decode metrics: %v", err)
		}
		mu.Lock()
		for _, resource := range request.ResourceMetrics {
			for _, scope := range resource.ScopeMetrics {
				for _, metric := range scope.Metrics {
					for _, point := range metric.GetSum().GetDataPoints() {
						if metric.Name == "reka.telemetry.export_failures" {
							failures += point.GetAsInt()
						}
						if metric.Name == "otel.sdk.processor.span.processed" {
							for _, attr := range point.Attributes {
								if attr.Key == "error.type" && attr.Value.GetStringValue() == "queue_full" {
									dropped += point.GetAsInt()
								}
							}
						}
					}
				}
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
	})}
	go server.Serve(listener)
	defer server.Close()
	provider, err := Init(context.Background(), Config{ServiceName: "test", Socket: socket}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = provider.Shutdown(ctx)
	}()
	tracer := provider.traces.Tracer("drop-test")
	for range 256 {
		_, span := tracer.Start(context.Background(), "test")
		span.End()
	}
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("exporter did not start")
	}
	started := time.Now()
	for range 5000 {
		_, span := tracer.Start(context.Background(), "test")
		span.End()
	}
	if time.Since(started) > time.Second {
		t.Fatal("full telemetry queue blocked span completion")
	}
	released.Do(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = provider.traces.ForceFlush(ctx)
	if err := provider.metrics.ForceFlush(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if dropped == 0 || failures == 0 {
		t.Fatalf("telemetry loss was invisible: dropped=%d export_failures=%d", dropped, failures)
	}
}
