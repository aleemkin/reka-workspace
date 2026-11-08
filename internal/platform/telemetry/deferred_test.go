package telemetry

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestMetricsExportCanBeDeferred(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	socket := filepath.Join(t.TempDir(), "otel.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	paths := map[string]int{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		paths[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
	})}
	go server.Serve(listener)
	defer server.Close()
	p, err := Init(context.Background(), Config{ServiceName: "deferred", Socket: socket}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, end := Start(context.Background(), "test.deferred")
	Event(ctx, "test")
	end(nil)
	stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = p.Shutdown(stop); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if paths["/v1/traces"] == 0 || paths["/v1/metrics"] != 0 {
		t.Fatalf("unexpected signal export: %v", paths)
	}
}
