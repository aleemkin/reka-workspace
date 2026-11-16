package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/core/auth"
	localbilling "github.com/aleemkin/reka/internal/core/billing"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/httpapi"
	"github.com/aleemkin/reka/internal/core/notes"
	"github.com/aleemkin/reka/internal/core/practice"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/tlsconfig"
	"github.com/aleemkin/reka/internal/core/vault"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

func (application *App) configureAPI(cfg Config, persistence *store.Store, commerceEngine *localbilling.Local, startTime time.Time, clock model.Clock, idGen model.IDGen) error {
	database := application.db
	jobQueue := application.jobQueue
	// Resolve this process identity.
	serverID := cfg.ServerID
	if serverID == "" {
		serverID = model.NewULIDGen().NewID()
	}
	tlsInfo, err := tlsconfig.LoadTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return fmt.Errorf("setting up TLS: %w", err)
	}
	tlsListener, err := tls.Listen("tcp", cfg.HTTPSAddr, tlsInfo.Config)
	if err != nil {
		return fmt.Errorf("binding HTTPS listener on %q: %w", cfg.HTTPSAddr, err)
	}
	application.listener = tlsListener
	tcpAddr, ok := tlsListener.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("unexpected listener address type: %T", tlsListener.Addr())
	}

	asrClient, err := asr.NewGRPCEngine(cfg.InferenceRPCTarget)
	if err != nil {
		return err
	}
	application.rpcClosers = append(application.rpcClosers, asrClient)

	speechService := speech.NewService(asrClient)
	vaultSvc := vault.NewService(persistence, clock)
	notesSvc := notes.NewService(persistence, jobQueue, idGen, clock, application.logger)
	notesSvc.AdmitNote = func(ctx context.Context, vault, path, title, content string) error {
		p, err := application.aiService.PreflightForNote(ctx, vault, path, title, content)
		if err != nil {
			return err
		}
		if !p.Allowed {
			return fmt.Errorf("%s: request %d tokens + output %d + margin %d exceeds context %d", p.Reason, p.RequestTokens, p.OutputReserve, p.SafetyMargin, p.ContextTokens)
		}
		return nil
	}
	practiceSvc := practice.NewService(persistence)
	submissions := practice.NewSubmissions(persistence, speechService, jobQueue, idGen, clock)
	application.attemptNotifications = practice.NewNotifications()
	submissions.SetNotifications(application.attemptNotifications)

	var googleClient auth.GoogleClient
	if cfg.GoogleClientID != "" {
		googleClient = auth.NewGoogleClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
	} else {
		application.logger.Warn("Google sign-in disabled; set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to enable it")
	}
	authSvc := auth.NewService(persistence.Auth(), googleClient, idGen, clock)
	var nativeClients []auth.NativeClient
	if cfg.NativeClientsJSON != "" {
		if err := json.Unmarshal([]byte(cfg.NativeClientsJSON), &nativeClients); err != nil {
			return fmt.Errorf("invalid NATIVE_CLIENTS JSON")
		}
	}
	if err := authSvc.SetNativeClients(nativeClients); err != nil {
		return err
	}

	readiness := application.readiness
	router := httpapi.NewRouter(httpapi.RouterConfig{
		DownloadDirectory: cfg.DownloadDirectory,
		AIService:         application.aiService,
		Startup:           application.lifecycle.startup, Liveness: application.lifecycle.live, Readiness: readiness, TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		Billing: commerceEngine, PublicBaseURL: cfg.PublicBaseURL, Hosted: true, Database: database,
		AudioMaxBytes: cfg.AudioMaxBytes, AudioConcurrency: cfg.AudioConcurrency, AudioPerTenant: cfg.AudioPerTenant,
		ServerID:      serverID,
		Version:       cfg.Version,
		SPKIPin:       tlsInfo.SPKIPin,
		Host:          cfg.PublicBaseURL,
		StartTime:     startTime,
		Logger:        application.logger,
		AuthService:   authSvc,
		SpeechService: speechService,
		ASRURL:        cfg.InferenceRPCTarget,

		VaultService:    vaultSvc,
		NotesService:    notesSvc,
		PracticeService: practiceSvc,
		Submissions:     submissions,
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

	application.serverID = serverID
	application.tlsInfo = tlsInfo
	application.listener = tlsListener
	application.actualPort = tcpAddr.Port
	application.httpServer = httpServer
	application.logger.Info("API initialized", "server_id", serverID, "startup_ms", time.Since(startTime).Milliseconds())
	return nil
}
