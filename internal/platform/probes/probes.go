// Package probes serves plain-HTTP liveness and readiness endpoints for
// Kubernetes on a private port, separate from mTLS service traffic.
package probes

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"time"
)

// DefaultAddress is used when PROBE_ADDR is unset.
const DefaultAddress = ":8081"

// Check reports whether a dependency is ready to serve traffic.
type Check func(context.Context) error

// Address returns the configured probe listen address.
func Address() string {
	if addr := os.Getenv("PROBE_ADDR"); addr != "" {
		return addr
	}
	return DefaultAddress
}

// Handler returns /livez, which succeeds while the process runs, and /readyz,
// which succeeds only when every check passes. Check errors are not exposed.
func Handler(checks ...Check) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		for _, check := range checks {
			if err := check(ctx); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

// Serve runs the probe server until ctx ends.
func Serve(ctx context.Context, addr string, checks ...Check) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return ServeListener(ctx, listener, checks...)
}

// ServeListener serves an already-bound listener, allowing startup to report
// address conflicts synchronously before accepting application traffic.
func ServeListener(ctx context.Context, listener net.Listener, checks ...Check) error {
	server := &http.Server{Handler: Handler(checks...), ReadHeaderTimeout: 5 * time.Second}
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(listener) }()
	select {
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

// Go starts the probe server in the background and returns a channel that
// receives its terminal error.
func Go(ctx context.Context, checks ...Check) <-chan error {
	errs := make(chan error, 1)
	go func() { errs <- Serve(ctx, Address(), checks...) }()
	return errs
}
