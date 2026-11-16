package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/aleemkin/reka/internal/platform/probes"
	"github.com/aleemkin/reka/internal/platform/transport"
)

// Start serves internal HTTP probes and starts the configured API and worker roles.
func (application *App) Start(ctx context.Context) error {
	probeListener, err := net.Listen("tcp", probes.Address())
	if err != nil {
		return fmt.Errorf("binding probe listener: %w", err)
	}
	runnerCtx, runnerCancel := context.WithCancel(context.Background())
	application.runnerCancel = runnerCancel
	if application.aiService != nil && application.runner != nil {
		application.background.Add(1)
		go func() { defer application.background.Done(); application.aiService.Maintenance(runnerCtx) }()
	}
	application.background.Add(1)
	go func() {
		defer application.background.Done()
		if err := probes.ServeListener(runnerCtx, probeListener, application.readiness); err != nil {
			select {
			case application.serverErrCh <- err:
			default:
			}
		}
	}()
	if application.admission != nil {
		application.background.Add(1)
		go func() {
			defer application.background.Done()
			if err := application.admission(runnerCtx); err != nil {
				select {
				case application.serverErrCh <- err:
				default:
				}
			}
		}()
	}
	if application.maintenance != nil {
		application.background.Add(1)
		go func() { defer application.background.Done(); application.maintenance(runnerCtx) }()
	}
	if application.runner != nil {
		application.background.Add(1)
		go func() {
			defer application.background.Done()
			application.jobQueue.Listen(runnerCtx, application.db.Writer())
		}()
		application.runner.Start(runnerCtx)
		application.logger.Info("job runner started")
	}
	if application.attemptNotifications != nil {
		application.background.Add(1)
		go func() {
			defer application.background.Done()
			application.attemptNotifications.Listen(runnerCtx, application.db.Writer())
		}()
	}
	if application.lifecycle != nil {
		application.lifecycle.started.Store(true)
	}
	if application.httpServer == nil {
		return nil
	}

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
	if application.httpServer != nil {
		if err := application.httpServer.Shutdown(ctx); err != nil {
			application.logger.Warn("HTTP drain failed")
			_ = application.httpServer.Close()
		}
		if err := application.listener.Close(); err != nil && err != net.ErrClosed {
			application.logger.Debug("listener close", "error", err)
		}
	}
	if application.runner != nil {
		application.runner.Stop(ctx)
	}
	if application.runnerCancel != nil {
		application.runnerCancel()
	}
	backgroundDone := make(chan struct{})
	go func() { application.background.Wait(); close(backgroundDone) }()
	select {
	case <-backgroundDone:
	case <-ctx.Done():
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
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = application.Stop(shutdown)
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
