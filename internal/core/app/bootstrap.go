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
	stdsync "sync"
	"time"

	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	localbilling "github.com/aleemkin/reka/internal/core/billing"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	payments "github.com/aleemkin/reka/internal/core/billing/payments"
	"github.com/aleemkin/reka/internal/core/billing/rpcserver"
	"github.com/aleemkin/reka/internal/core/billing/workersai"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/httpapi"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/service/ai"
	"github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/service/auth"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/service/vault"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/postgres"
	"github.com/aleemkin/reka/internal/core/tlsconfig"
	"github.com/aleemkin/reka/internal/core/worker"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/platform/transport"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

// New wires the hosted service after checking activation and schema compatibility.
func New(cfg Config, logger *slog.Logger) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	telemetryProvider, err := telemetry.Init(context.Background(), telemetry.Config{ServiceName: "reka-core", Version: cfg.Version, Endpoint: cfg.TelemetryEndpoint}, logger)
	if err != nil {
		return nil, err
	}
	logger = telemetryProvider.Logger
	success := false
	var rpcClosers []io.Closer
	defer func() {
		if !success {
			for _, closer := range rpcClosers {
				_ = closer.Close()
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = telemetryProvider.Shutdown(ctx)
		}
	}()

	startTime := time.Now()
	logger.Info("bootstrapping reka application",
		"version", cfg.Version,
		"https_addr", cfg.HTTPSAddr,
	)

	persistence, err := store.Open(cfg.DatabaseURL, logger)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	database := persistence.DB()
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
	billingConfig, err := accounting.LoadConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	engine, err := accounting.New(startupCtx, database.Writer(), billingConfig)
	if err != nil {
		return nil, err
	}
	gateway, err := localbilling.PaymentGateway(engine.Config())
	if err != nil {
		return nil, err
	}
	paymentService := &payments.Service{Engine: engine, Gateway: gateway}
	commerceEngine := &localbilling.Local{Engine: engine, Payments: paymentService}

	slog.SetDefault(logger)
	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	jobQueue := jobs.NewJobQueue(persistence.Jobs())
	// ChatGPT learning is funded by the user subscription, not Commerce.
	jobQueue.PersonalAI = true
	jobQueue.Commerce = commerceEngine
	aiService, err := ai.New(database, cfg.ChatGPTCredentialKey)
	if err != nil {
		return nil, err
	}
	jobQueue.NeuronCeilings = commerceEngine.Config().TaskNeuronCeilings
	lifecycle := &lifecycleState{}
	checks := []func(context.Context) error{}

	application := &App{aiService: aiService, lifecycle: lifecycle, logger: logger, db: database, telemetry: telemetryProvider, jobQueue: jobQueue, serverErrCh: make(chan error, 1)}

	if cfg.RunsAPI() {
		accounts, err := pool.LoadFile(os.Getenv("WORKERS_AI_ACCOUNTS_FILE"), false)
		if err != nil {
			return nil, err
		}
		ledger, err := workersai.New(startupCtx, database.Writer(), engine, accounts)
		if err != nil {
			return nil, err
		}
		server, health, err := transport.NewServerTimeout(10*time.Second, "inference", "operator")
		if err != nil {
			return nil, err
		}
		pb.RegisterAdmissionServer(server, &rpcserver.Server{Engine: engine, WorkersAI: ledger})
		application.admission = func(ctx context.Context) error { return transport.Serve(ctx, server, health, cfg.AdmissionListen) }
		application.maintenance = func(ctx context.Context) {
			var wg stdsync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); paymentService.Run(ctx) }()
			go func() { defer wg.Done(); ledger.RunExpiry(ctx) }()
			wg.Wait()
		}
	}
	if cfg.RunsWorker() {
		runner := jobs.NewRunner(jobQueue)
		runner.AudioLimit = cfg.AudioConcurrency
		runner.Fair = true
		runner.Pools[0], runner.Pools[1], runner.Pools[2] = cfg.WorkerInteractive, cfg.WorkerBackground, cfg.WorkerMaintenance
		var llmProvider llm.LLMProvider = cfg.LLMProvider
		if llmProvider == nil {
			llmProvider = ai.Learning{Service: aiService}
		}
		worker.NewService(worker.Config{Store: persistence, LLMProvider: llmProvider, Clock: clock, IDGen: idGen, JobQueue: jobQueue}).Register(runner)
		application.runner = runner
	}

	if !cfg.RunsAPI() {
		application.readiness = lifecycle.readiness(database, checks)
		application.rpcClosers = rpcClosers
		success = true
		logger.Info("worker initialized", "startup_ms", time.Since(startTime).Milliseconds())
		return application, nil
	}

	// Resolve this process identity.
	serverID := cfg.ServerID
	if serverID == "" {
		serverID = model.NewULIDGen().NewID()
	}
	tlsInfo, err := tlsconfig.LoadTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("setting up TLS: %w", err)
	}
	tlsListener, err := tls.Listen("tcp", cfg.HTTPSAddr, tlsInfo.Config)
	if err != nil {
		return nil, fmt.Errorf("binding HTTPS listener on %q: %w", cfg.HTTPSAddr, err)
	}
	defer func() {
		if !success {
			_ = tlsListener.Close()
		}
	}()
	tcpAddr, ok := tlsListener.Addr().(*net.TCPAddr)
	if !ok {
		return nil, fmt.Errorf("unexpected listener address type: %T", tlsListener.Addr())
	}

	asrClient, err := asr.NewGRPCEngine(cfg.InferenceRPCTarget)
	if err != nil {
		return nil, err
	}
	rpcClosers = append(rpcClosers, asrClient)

	speechService := speech.NewService(asrClient)
	vaultSvc := vault.NewService(persistence.Vaults(), clock)
	syncSvc := sync.NewService(persistence, jobQueue, idGen, clock, logger)
	syncSvc.AdmitNote = func(ctx context.Context, vault, path, title, content string) error {
		p, err := aiService.PreflightForNote(ctx, vault, path, title, content)
		if err != nil {
			return err
		}
		if !p.Allowed {
			return fmt.Errorf("%s: request %d tokens + output %d + margin %d exceeds context %d", p.Reason, p.RequestTokens, p.OutputReserve, p.SafetyMargin, p.ContextTokens)
		}
		return nil
	}
	practiceSvc := practice.NewService(persistence)
	attemptSvc := attempt.NewService(persistence, speechService, jobQueue, idGen, clock)
	application.attemptNotifications = attempt.NewNotifications()
	attemptSvc.SetNotifications(application.attemptNotifications)

	var googleClient auth.GoogleClient
	if cfg.GoogleClientID != "" {
		googleClient = auth.NewGoogleClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
	} else {
		logger.Warn("Google sign-in disabled; set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to enable it")
	}
	authSvc := auth.NewService(persistence.Auth(), persistence.Vaults(), googleClient, idGen, clock)
	var nativeClients []auth.NativeClient
	if cfg.NativeClientsJSON != "" {
		if err := json.Unmarshal([]byte(cfg.NativeClientsJSON), &nativeClients); err != nil {
			return nil, fmt.Errorf("invalid NATIVE_CLIENTS JSON")
		}
	}
	if err := authSvc.SetNativeClients(nativeClients); err != nil {
		return nil, err
	}

	readiness := lifecycle.readiness(database, checks)
	application.readiness = readiness
	router := httpapi.NewRouter(httpapi.RouterConfig{
		DownloadDirectory: cfg.DownloadDirectory,
		AIService:         aiService,
		Startup:           lifecycle.startup, Liveness: lifecycle.live, Readiness: readiness, TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		Billing: commerceEngine, PublicBaseURL: cfg.PublicBaseURL, Hosted: true, Database: database,
		AudioMaxBytes: cfg.AudioMaxBytes, AudioConcurrency: cfg.AudioConcurrency, AudioPerTenant: cfg.AudioPerTenant,
		ServerID:      serverID,
		Version:       cfg.Version,
		SPKIPin:       tlsInfo.SPKIPin,
		Host:          cfg.PublicBaseURL,
		StartTime:     startTime,
		Logger:        logger,
		AuthService:   authSvc,
		SpeechService: speechService,
		ASRURL:        cfg.InferenceRPCTarget,

		VaultService:    vaultSvc,
		SyncService:     syncSvc,
		PracticeService: practiceSvc,
		AttemptService:  attemptSvc,
	})

	if cfg.Development {
		router = developmentHandler(router, authSvc, cfg.PublicBaseURL)
	}
	httpServer := &http.Server{
		Handler:           telemetry.HTTP(router),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	application.rpcClosers = rpcClosers
	application.serverID = serverID
	application.tlsInfo = tlsInfo
	application.listener = tlsListener
	application.actualPort = tcpAddr.Port
	application.httpServer = httpServer
	success = true
	logger.Info("API initialized", "server_id", serverID, "startup_ms", time.Since(startTime).Milliseconds())
	return application, nil
}
