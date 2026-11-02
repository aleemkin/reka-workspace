package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/aleemkin/reka-platform/transport"
)

// Start starts the job runner and HTTPS listener.
func (application *App) Start(ctx context.Context) error {
	runnerCtx, runnerCancel := context.WithCancel(context.Background())
	application.runnerCancel = runnerCancel
	application.runner.Start(runnerCtx)
	if application.lifecycle != nil {
		application.lifecycle.started.Store(true)
	}
	application.logger.Info("background job runner workers initialized")

	go func() {
		application.logger.Info("https server active",
			"listen_addr", application.listener.Addr().String(),
			"port", application.actualPort,
		)
		if err := application.httpServer.Serve(application.listener); err != nil && err != http.ErrServerClosed {
			application.serverErrCh <- err
		}
	}()

	return nil
}

// Stop withdraws readiness, stops claiming work, drains requests and jobs, then closes dependencies.
func (application *App) Stop(ctx context.Context) error {
	if application.lifecycle != nil {
		application.lifecycle.draining.Store(true)
		defer application.lifecycle.stopped.Store(true)
	}
	application.logger.Info("shutdown commenced; tearing down services")

	if application.runner != nil {
		application.runner.Drain()
	}
	if err := application.httpServer.Shutdown(ctx); err != nil {
		application.logger.Warn("HTTP drain failed")
		_ = application.httpServer.Close()
	}
	if application.runnerCancel != nil {
		application.runner.Stop(ctx)
		application.runnerCancel()
	}
	if err := application.listener.Close(); err != nil && err != net.ErrClosed {
		application.logger.Debug("listener close", "error", err)
	}

	for _, closer := range application.rpcClosers {
		_ = closer.Close()
	}
	if err := application.db.Close(); err != nil {
		application.logger.Warn("database close encountered error", "error", err)
	}

	application.logger.Info("server exited cleanly")
	if application.telemetry != nil {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		_ = application.telemetry.Shutdown(flushCtx)
		cancel()
	}
	return nil
}

// Run starts the application, blocks until SIGINT/SIGTERM is received or a fatal server
// error occurs, and executes graceful teardown.
func (application *App) Run(ctx context.Context) error {
	if err := application.Start(ctx); err != nil {
		return fmt.Errorf("starting server: %w", err)
	}

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-application.serverErrCh:
		shutdownCtx, cancel := context.WithTimeout(context.Background(), transport.DrainTimeout)
		defer cancel()
		_ = application.Stop(shutdownCtx)
		return fmt.Errorf("server error: %w", err)
	case <-sigCtx.Done():
		application.logger.Info("shutdown signal received; commencing graceful teardown")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), transport.DrainTimeout)
		defer cancel()
		return application.Stop(shutdownCtx)
	}
}
