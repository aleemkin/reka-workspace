// Package app provides the composition root, dependency injection, and lifecycle
// management for the reka-server daemon, coordinating storage bootstrapping,
// HTTPS and RPC clients, worker pools, and graceful teardown.
package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"

	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/tlsconfig"
	"github.com/aleemkin/reka-platform/telemetry"
)

// App encapsulates the initialized dependencies, listeners, background workers,
// and state of a running reka-server instance.
type App struct {
	rpcClosers   []io.Closer
	lifecycle    *lifecycleState
	logger       *slog.Logger
	db           db.Database
	store        store.Store
	serverID     string
	tlsInfo      *tlsconfig.TLSInfo
	listener     net.Listener
	actualPort   int
	httpServer   *http.Server
	runner       *jobs.Runner
	runnerCancel context.CancelFunc
	telemetry    *telemetry.Provider
	serverErrCh  chan error
}

// Store returns the unified persistence store.
func (application *App) Store() store.Store {
	return application.store
}

// Addr returns the full host:port address string of the active HTTPS listener.
func (application *App) Addr() string {
	return application.listener.Addr().String()
}

// Port returns the TCP port number assigned to the active listener.
func (application *App) Port() int {
	return application.actualPort
}

// ServerID returns the persistent ULID identifier of this server node.
func (application *App) ServerID() string {
	return application.serverID
}

// SPKIPin returns the base64-encoded SHA-256 SPKI fingerprint of the server's TLS certificate.
func (application *App) SPKIPin() string {
	return application.tlsInfo.SPKIPin
}

// DB returns the PostgreSQL database boundary.
func (application *App) DB() db.Database {
	return application.db
}
