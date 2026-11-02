// Package app provides the composition root, dependency injection, and lifecycle
// management for the reka-server daemon, coordinating storage bootstrapping,
// HTTPS and RPC clients, worker pools, and graceful teardown.
package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aleemkin/reka-commerce/bootstrap"
	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/llm/client"
	"github.com/aleemkin/reka-core/internal/netx"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/billing"
	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/postgres"
	"github.com/aleemkin/reka-core/internal/worker"
	"github.com/aleemkin/reka-platform/telemetry"
	"github.com/aleemkin/reka-platform/transport"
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
	tlsInfo      *netx.TLSInfo
	listener     net.Listener
	actualPort   int
	httpServer   *http.Server
	runner       *jobs.Runner
	runnerCancel context.CancelFunc
	telemetry    *telemetry.Provider
	serverErrCh  chan error
}

// New wires the hosted service after checking activation and schema compatibility.
func New(cfg Config, logger *slog.Logger) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	telemetryProvider, err := telemetry.Init(context.Background(), telemetry.Config{ServiceName: "reka-core", Version: cfg.Version, Socket: cfg.TelemetrySocket, LogPath: cfg.LogPath}, logger)
	if err != nil {
		return nil, err
	}
	logger = telemetryProvider.Logger
	success := false
	var rpcClosers []io.Closer
	defer func() {
		if !success {
			for _, c := range rpcClosers {
				_ = c.Close()
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = telemetryProvider.Shutdown(ctx)
		}
	}()

	startTime := time.Now()
	logger.Info("bootstrapping reka application",
		"version", cfg.Version,
		"data_dir", cfg.DataDir,
		"https_addr", cfg.HTTPSAddr,
	)

	// Ensure the runtime data directory.
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		return nil, fmt.Errorf("creating data directory: %w", err)
	}

	st, err := store.Open(cfg.DatabaseURL, logger)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	database := st.DB()
	defer func() {
		if !success {
			_ = database.Close()
		}
	}()
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelStartup()
	if err = bootstrap.RequireReady(startupCtx, database.Writer()); err != nil {
		return nil, err
	}
	if err = postgres.CheckSchema(startupCtx, database.Reader()); err != nil {
		return nil, err
	}
	database.Writer().SetMaxOpenConns(cfg.CoreDBMaxConns)
	database.Writer().SetMaxIdleConns(cfg.CoreDBMaxConns)
	conn, err := transport.DialTimeout(cfg.CommerceRPCTarget, 10*time.Second)
	if err != nil {
		return nil, err
	}
	rpcClosers = append(rpcClosers, conn)
	commerceEngine, err := commerce.NewClient(startupCtx, conn)
	if err != nil {
		return nil, fmt.Errorf("initializing commerce client: %w", err)
	}
	billingSvc := &billing.Service{Engine: commerceEngine, Database: database, ModelModes: cfg.ModelProfiles()}

	// Resolve this process identity.
	serverID := cfg.ServerID
	if serverID == "" {
		serverID = model.NewULIDGen().NewID()
	}
	logger.Info("server identity initialized", "server_id", serverID)

	tlsInfo, err := netx.LoadTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("setting up TLS: %w", err)
	}
	logger.Info("tls infrastructure ready", "spki_pin", tlsInfo.SPKIPin)

	// Bind the HTTPS listener.
	tlsListener, err := tls.Listen("tcp", cfg.HTTPSAddr, tlsInfo.Config)
	if err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("binding HTTPS listener on %q: %w", cfg.HTTPSAddr, err)
	}

	defer func() {
		if !success {
			_ = tlsListener.Close()
		}
	}()

	tcpAddr, ok := tlsListener.Addr().(*net.TCPAddr)
	if !ok {
		_ = tlsListener.Close()
		_ = database.Close()
		return nil, fmt.Errorf("unexpected listener address type: %T", tlsListener.Addr())
	}
	actualPort := tcpAddr.Port

	primaryHost := cfg.PublicBaseURL

	// Wire repositories and durable workers.
	slog.SetDefault(logger)
	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	vaultLock := vault.NewLockManager()
	broadcaster := attempt.NewBroadcaster()
	jobQueue := jobs.NewJobQueue(st.Jobs())
	jobQueue.SetModelProfiles(cfg.ModelProfiles())
	jobQueue.Commerce = commerceEngine
	if err := jobQueue.BackfillRouting(context.Background()); err != nil {
		_ = tlsListener.Close()
		_ = database.Close()
		return nil, err
	}
	runner := jobs.NewRunner(jobQueue)
	runner.AudioLimit = cfg.AudioConcurrency
	runner.Fair = true
	if cfg.WorkerInteractive > 0 {
		runner.Pools[0] = cfg.WorkerInteractive
	}
	if cfg.WorkerBackground > 0 {
		runner.Pools[1] = cfg.WorkerBackground
	}
	if cfg.WorkerMaintenance > 0 {
		runner.Pools[2] = cfg.WorkerMaintenance
	}

	var llmProvider llm.LLMProvider = cfg.LLMProvider
	if llmProvider == nil {
		llmProvider, err = client.NewGRPC(cfg.LLMRPCTarget)
		if err != nil {
			_ = tlsListener.Close()
			return nil, err
		}
		rpcClosers = append(rpcClosers, llmProvider.(io.Closer))
	}

	// Register domain job handlers.
	workerSvc := worker.NewService(worker.Config{
		Store:       st,
		LLMProvider: llmProvider,
		ModelFast:   cfg.BalancedModel,
		Clock:       clock,
		IDGen:       idGen,
		Broadcaster: broadcaster,
		JobQueue:    jobQueue,
		VaultLock:   vaultLock,
	})
	workerSvc.Register(runner)

	// Wire authenticated domain services.
	asrClient, err := asr.NewGRPCEngine(cfg.WhisperRPCTarget)
	if err != nil {
		_ = tlsListener.Close()
		return nil, err
	}
	rpcClosers = append(rpcClosers, asrClient)

	speechService := speech.NewService(asrClient)
	vaultSvc := vault.NewService(st.Vaults(), clock)
	syncSvc := sync.NewFromStore(st, jobQueue, idGen, clock, logger)
	practiceSvc := practice.NewFromStore(st, vaultLock)
	attemptSvc := attempt.NewFromStore(speechService, st, broadcaster, jobQueue, idGen, clock)

	var googleClient auth.GoogleClient
	if cfg.GoogleClientID != "" {
		googleClient = auth.NewGoogleClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
		logger.Info("google oauth 2 client initialized", "client_id", cfg.GoogleClientID, "redirect_url", cfg.GoogleRedirectURL)
	} else {
		logger.Warn("google oauth 2 client not configured; set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to enable web login")
	}
	authSvc := auth.NewService(st.Auth(), st.Vaults(), googleClient, idGen, clock)
	var nativeClients []auth.NativeClient
	if cfg.NativeClientsJSON != "" {
		if err := json.Unmarshal([]byte(cfg.NativeClientsJSON), &nativeClients); err != nil {
			_ = tlsListener.Close()
			_ = database.Close()
			return nil, fmt.Errorf("invalid NATIVE_CLIENTS JSON")
		}
	}
	if err := authSvc.SetNativeClients(nativeClients); err != nil {
		_ = tlsListener.Close()
		_ = database.Close()
		return nil, err
	}

	lifecycle := &lifecycleState{}
	checks := []func(context.Context) error{func(ctx context.Context) error { return transport.Check(ctx, conn) }, asrClient.Ping}
	if health, ok := llmProvider.(interface{ Ping(context.Context) error }); ok {
		checks = append(checks, health.Ping)
	}
	readiness := lifecycle.readiness(database, checks)
	router := httpapi.NewRouter(httpapi.RouterConfig{
		Startup: lifecycle.startup, Liveness: lifecycle.live, Readiness: readiness, TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		BillingService: billingSvc, PublicBaseURL: cfg.PublicBaseURL, Hosted: true, Database: database,
		AudioMaxBytes: cfg.AudioMaxBytes, AudioConcurrency: cfg.AudioConcurrency, AudioPerTenant: cfg.AudioPerTenant,
		ServerID:      serverID,
		Version:       cfg.Version,
		SPKIPin:       tlsInfo.SPKIPin,
		Host:          primaryHost,
		StartTime:     startTime,
		Logger:        logger,
		AuthService:   authSvc,
		SpeechService: speechService,
		ASRURL:        cfg.WhisperRPCTarget,

		VaultService:    vaultSvc,
		SyncService:     syncSvc,
		PracticeService: practiceSvc,
		AttemptService:  attemptSvc,
	})

	httpServer := &http.Server{
		Handler:           telemetry.HTTP(router),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	success = true
	return &App{
		lifecycle: lifecycle,
		logger:    logger,
		db:        database,
		telemetry: telemetryProvider, rpcClosers: rpcClosers,
		store:       st,
		serverID:    serverID,
		tlsInfo:     tlsInfo,
		listener:    tlsListener,
		actualPort:  actualPort,
		httpServer:  httpServer,
		runner:      runner,
		serverErrCh: make(chan error, 1),
	}, nil
}

// Store returns the unified persistence store.
func (a *App) Store() store.Store {
	return a.store
}

// Addr returns the full host:port address string of the active HTTPS listener.
func (a *App) Addr() string {
	return a.listener.Addr().String()
}

// Port returns the TCP port number assigned to the active listener.
func (a *App) Port() int {
	return a.actualPort
}

// ServerID returns the persistent ULID identifier of this server node.
func (a *App) ServerID() string {
	return a.serverID
}

// SPKIPin returns the base64-encoded SHA-256 SPKI fingerprint of the server's TLS certificate.
func (a *App) SPKIPin() string {
	return a.tlsInfo.SPKIPin
}

// DB returns the PostgreSQL database boundary.
func (a *App) DB() db.Database {
	return a.db
}

// Start starts the job runner and HTTPS listener.
func (a *App) Start(ctx context.Context) error {
	runnerCtx, runnerCancel := context.WithCancel(context.Background())
	a.runnerCancel = runnerCancel
	a.runner.Start(runnerCtx)
	if a.lifecycle != nil {
		a.lifecycle.started.Store(true)
	}
	a.logger.Info("background job runner workers initialized")

	go func() {
		a.logger.Info("https server active",
			"listen_addr", a.listener.Addr().String(),
			"port", a.actualPort,
		)
		if err := a.httpServer.Serve(a.listener); err != nil && err != http.ErrServerClosed {
			a.serverErrCh <- err
		}
	}()

	return nil
}

// Stop withdraws readiness, stops claiming work, drains requests and jobs, then closes dependencies.
func (a *App) Stop(ctx context.Context) error {
	if a.lifecycle != nil {
		a.lifecycle.draining.Store(true)
		defer a.lifecycle.stopped.Store(true)
	}
	a.logger.Info("shutdown commenced; tearing down services")

	if a.runner != nil {
		a.runner.Drain()
	}
	if err := a.httpServer.Shutdown(ctx); err != nil {
		a.logger.Warn("HTTP drain failed")
		_ = a.httpServer.Close()
	}
	if a.runnerCancel != nil {
		a.runner.Stop(ctx)
		a.runnerCancel()
	}
	if err := a.listener.Close(); err != nil && err != net.ErrClosed {
		a.logger.Debug("listener close", "error", err)
	}

	for _, c := range a.rpcClosers {
		_ = c.Close()
	}
	if err := a.db.Close(); err != nil {
		a.logger.Warn("database close encountered error", "error", err)
	}

	a.logger.Info("server exited cleanly")
	if a.telemetry != nil {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		_ = a.telemetry.Shutdown(flushCtx)
		cancel()
	}
	return nil
}

// Run starts the application, blocks until SIGINT/SIGTERM is received or a fatal server
// error occurs, and executes graceful teardown.
func (a *App) Run(ctx context.Context) error {
	if err := a.Start(ctx); err != nil {
		return fmt.Errorf("starting server: %w", err)
	}

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-a.serverErrCh:
		shutdownCtx, cancel := context.WithTimeout(context.Background(), transport.DrainTimeout)
		defer cancel()
		_ = a.Stop(shutdownCtx)
		return fmt.Errorf("server error: %w", err)
	case <-sigCtx.Done():
		a.logger.Info("shutdown signal received; commencing graceful teardown")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), transport.DrainTimeout)
		defer cancel()
		return a.Stop(shutdownCtx)
	}
}
