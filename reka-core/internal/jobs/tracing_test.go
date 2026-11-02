package jobs_test

import (
	"context"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/jobs"

	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-platform/telemetry"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// HTTP, durable storage, provider HTTP and hosted mTLS gRPC must remain one trace.
func TestRequestJobHTTPAndGRPCTrace(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	directory := t.TempDir()
	collectorSocket := filepath.Join(directory, "o.sock")
	collectorListener, err := net.Listen("unix", collectorSocket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var spans []*tracepb.Span
	collector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if r.URL.Path == "/v1/traces" {
			var payload collectortrace.ExportTraceServiceRequest
			if err := proto.Unmarshal(raw, &payload); err != nil {
				t.Error(err)
			}
			mu.Lock()
			for _, resource := range payload.ResourceSpans {
				for _, scope := range resource.ScopeSpans {
					spans = append(spans, scope.Spans...)
				}
			}
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(200)
	})}
	go collector.Serve(collectorListener)
	defer collector.Close()
	provider, err := telemetry.Init(context.Background(), telemetry.Config{ServiceName: "trace-fixture", Socket: collectorSocket}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = provider.Shutdown(ctx)
	}()
	sidecar := httptest.NewServer(telemetry.HTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })))
	defer sidecar.Close()
	client := sidecar.Client()
	client.Transport = telemetry.Transport(client.Transport)
	pki := testkit.New(t)
	pki.Role("llm")
	rpcServer, _, err := transport.NewServer("core")
	if err != nil {
		t.Fatal(err)
	}
	rpcListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go rpcServer.Serve(rpcListener)
	defer rpcServer.Stop()
	defer rpcListener.Close()
	pki.Role("core")
	rpc, err := transport.Dial(rpcListener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer rpc.Close()
	database := setupTestDB(t)
	queue := jobs.NewJobQueue(system.NewJobRepo(database))
	runner := jobs.NewRunner(queue)
	processed := make(chan error, 1)
	runner.RegisterHandler("trace_fixture", func(ctx context.Context, _ []byte) error {
		request, _ := http.NewRequestWithContext(ctx, "GET", sidecar.URL+"/healthz", nil)
		response, err := client.Do(request)
		if response != nil {
			response.Body.Close()
		}
		if err == nil {
			err = transport.Check(ctx, rpc)
		}
		processed <- err
		return err
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.Start(ctx)
	front := httptest.NewServer(telemetry.HTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := queue.Enqueue(r.Context(), "trace_fixture", 0, nil, "", 0); err != nil {
			t.Error(err)
		}
		w.WriteHeader(202)
	})))
	defer front.Close()
	response, err := http.Get(front.URL + "/enqueue")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	select {
	case err := <-processed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("job did not run")
	}
	runner.Stop(context.Background())
	flush, cancelFlush := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelFlush()
	if err := provider.Shutdown(flush); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	traceID := ""
	haveJob, servers, clients, rpcCalls := false, 0, 0, 0
	for _, span := range spans {
		if span.Name == "job.trace_fixture" {
			haveJob = true
			traceID = hex.EncodeToString(span.TraceId)
			if len(span.ParentSpanId) != 8 {
				t.Error("job lost producer parent")
			}
		}
	}
	for _, span := range spans {
		if hex.EncodeToString(span.TraceId) != traceID {
			continue
		}
		if span.Kind == tracepb.Span_SPAN_KIND_SERVER {
			servers++
		}
		if span.Kind == tracepb.Span_SPAN_KIND_CLIENT {
			clients++
		}
		if span.Name == "/grpc.health.v1.Health/Check" {
			rpcCalls++
		}
	}
	if !haveJob || servers < 2 || clients < 1 || rpcCalls != 2 {
		t.Fatalf("broken request/job/UDS/gRPC trace: job=%v servers=%d clients=%d rpc=%d", haveJob, servers, clients, rpcCalls)
	}
}
