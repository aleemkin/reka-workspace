package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/postgres"
	"github.com/aleemkin/reka/internal/platform/postgres/bootstrap"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/speech/recordings"
)

type RecordingStore interface {
	practice.RecordingStorage
	practice.RecordingReader
}

func New(cfg Config, logger *slog.Logger) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	serviceName := map[string]string{
		RoleAPI: "reka-api", RoleWorker: "reka-learning", RoleIngest: "reka-ingest", RoleTranscribe: "reka-transcribe",
	}[cfg.Role]
	obs, err := telemetry.Init(context.Background(), telemetry.Config{ServiceName: serviceName, Version: cfg.Version, Endpoint: cfg.TelemetryEndpoint}, logger)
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
		if application.db != nil {
			_ = application.db.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = obs.Shutdown(ctx)
	}()
	startTime := time.Now()
	application.logger.Info("bootstrapping reka application", "version", cfg.Version, "http_addr", cfg.HTTPAddr)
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
	connections := cfg.CoreDBMaxConns + 1
	database.Writer().SetMaxOpenConns(connections)
	database.Writer().SetMaxIdleConns(connections)
	slog.SetDefault(application.logger)
	clock, ids := model.RealClock{}, model.NewULIDGen()
	application.readiness = application.lifecycle.readiness(database, nil)
	switch cfg.Role {
	case RoleAPI:
		err = application.configureAPI(cfg, persistence, startTime, clock, ids)
	case RoleIngest:
		err = application.configureIngestion(cfg, persistence, clock, ids)
	case RoleWorker:
		err = application.configureWorker(cfg, persistence, clock, ids)
	case RoleTranscribe:
		err = application.configureTranscription(cfg, persistence, clock)
	}
	if err != nil {
		return nil, err
	}
	success = true
	return application, nil
}

func (c Config) openRecordingStore() (RecordingStore, error) {
	if c.RecordingStorage != nil {
		return c.RecordingStorage, nil
	}
	return recordings.New(c.Recordings, c.Development)
}
