package app

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"

	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

type App struct {
	backgroundTask func(context.Context)
	background     sync.WaitGroup
	readiness      func(context.Context) error
	lifecycle      *lifecycleState
	logger         *slog.Logger
	db             db.Database

	listener     net.Listener
	actualPort   int
	httpServer   *http.Server
	runner       *jobs.Runner
	runnerCancel context.CancelFunc
	telemetry    *telemetry.Provider
	serverErrCh  chan error
}

func (application *App) Port() int {
	return application.actualPort
}
