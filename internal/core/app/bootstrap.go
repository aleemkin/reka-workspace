package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/aleemkin/reka/internal/core/ai"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/postgres"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// New opens shared dependencies, then wires the configured API and worker roles.
func New(cfg Config, logger *slog.Logger) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	obs, err := telemetry.Init(context.Background(), telemetry.Config{ServiceName: "reka-core", Version: cfg.Version, Endpoint: cfg.TelemetryEndpoint}, logger)
	if err != nil {
		return nil, err
	}
	application := &App{logger: obs.Logger, telemetry: obs, lifecycle: &lifecycleState{}, serverErrCh: make(chan error, 1)}
	success := false
	defer func() {
		if success {
			return
		}
		if application.listener != nil {
			_ = application.listener.Close()
		}
		for _, closer := range application.rpcClosers {
			_ = closer.Close()
		}
		if application.db != nil {
			_ = application.db.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = obs.Shutdown(ctx)
	}()
	startTime := time.Now()
	application.logger.Info("bootstrapping reka application", "version", cfg.Version, "https_addr", cfg.HTTPSAddr)
	persistence, err := store.Open(cfg.DatabaseURL, application.logger)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	database := persistence.DB()
	application.db = database
	startupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := bootstrap.RequireReady(startupCtx, database.Writer()); err != nil {
		return nil, err
	}
	if err := postgres.CheckSchema(startupCtx, database.Reader()); err != nil {
		return nil, err
	}
	// Dedicated LISTEN sessions must not consume the query connection budget.
	connections := cfg.CoreDBMaxConns
	if cfg.RunsWorker() {
		connections++
	}
	if cfg.RunsAPI() {
		connections++
	}
	database.Writer().SetMaxOpenConns(connections)
	database.Writer().SetMaxIdleConns(connections)
	billing, err := openBilling(startupCtx, database)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(application.logger)
	clock, ids := model.RealClock{}, model.NewULIDGen()
	queue := jobs.NewJobQueue(persistence.Jobs())
	// ChatGPT learning is funded by the user subscription, not Commerce.
	queue.PersonalAI = true
	queue.Commerce = billing
	queue.NeuronCeilings = billing.Config().TaskNeuronCeilings
	application.jobQueue = queue
	application.aiService, err = ai.New(database, cfg.ChatGPTCredentialKey)
	if err != nil {
		return nil, err
	}
	application.readiness = application.lifecycle.readiness(database, nil)
	if cfg.RunsAPI() {
		if err := application.configureAdmission(startupCtx, cfg, billing); err != nil {
			return nil, err
		}
	}
	if cfg.RunsWorker() {
		application.configureWorker(cfg, persistence, clock, ids)
	}
	if cfg.RunsAPI() {
		if err := application.configureAPI(cfg, persistence, billing, startTime, clock, ids); err != nil {
			return nil, err
		}
	} else {
		application.logger.Info("worker initialized", "startup_ms", time.Since(startTime).Milliseconds())
	}
	success = true
	return application, nil
}
