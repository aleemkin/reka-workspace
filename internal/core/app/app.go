// Package app is Core's composition root. One process runs the HTTPS API, the
// durable job worker, or both, and owns their startup and graceful shutdown.
package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"

	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/service/ai"
	"github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/tlsconfig"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// App holds a running Core process: its listeners, job runner and clients.
type App struct {
	admission            func(context.Context) error
	maintenance          func(context.Context)
	aiService            *ai.Service
	jobQueue             *jobs.JobQueue
	attemptNotifications *attempt.Notifications
	background           sync.WaitGroup
	readiness            func(context.Context) error
	rpcClosers           []io.Closer
	lifecycle            *lifecycleState
	logger               *slog.Logger
	db                   db.Database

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

// Port returns the TCP port number assigned to the active listener.
func (application *App) Port() int {
	return application.actualPort
}

// ServerID returns the ULID identifier of this server process.
func (application *App) ServerID() string {
	return application.serverID
}

// SPKIPin returns the base64-encoded SHA-256 SPKI fingerprint of the server's TLS certificate.
func (application *App) SPKIPin() string {
	return application.tlsInfo.SPKIPin
}
