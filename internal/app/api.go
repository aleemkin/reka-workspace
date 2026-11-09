package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/ai/tutor"
	"github.com/aleemkin/reka/internal/auth"
	"github.com/aleemkin/reka/internal/httpapi"
	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/practice"
	speechdb "github.com/aleemkin/reka/internal/speech/postgres"
	"github.com/aleemkin/reka/internal/speech/ttsclient"
)

func (application *App) configureAPI(cfg Config, persistence *store.Store, startTime time.Time, clock model.Clock, idGen model.IDGen) error {
	database := application.db
	couch, err := couchdb.New(cfg.CouchDBURL, cfg.CouchDBUser, cfg.CouchDBPassword)
	if err != nil {
		return err
	}
	aiService, err := ai.New(database, cfg.ChatGPTCredentialKey)
	if err != nil {
		return err
	}
	objects, err := cfg.openRecordingStore()
	if err != nil {
		return err
	}
	application.readiness = application.lifecycle.readiness(database, []func(context.Context) error{couch.Ping})
	jobQueue := persistence.NewJobQueue()
	serverID := cfg.ServerID
	if serverID == "" {
		serverID = model.NewULIDGen().NewID()
	}
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("binding HTTP listener on %q: %w", cfg.HTTPAddr, err)
	}
	application.listener = listener
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("unexpected listener address type: %T", listener.Addr())
	}

	vaultSvc := vault.NewService(persistence, clock)
	notesSvc := notes.NewService(persistence, jobQueue, idGen, clock, application.logger)

	practiceSvc := practice.NewService(persistence)
	submissions := practice.NewSubmissions(persistence, objects, jobQueue, idGen, clock)
	submissions.SetUploadLimits(cfg.AudioMaxBytes, cfg.AudioPerTenant)
	notifications := practice.NewNotifications()
	submissions.SetNotifications(notifications)
	application.backgroundTask = func(ctx context.Context) {
		notifications.Listen(ctx, database.Writer())
	}

	var googleClient auth.GoogleClient
	if cfg.GoogleClientID != "" {
		googleClient = auth.NewGoogleClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
	} else {
		application.logger.Warn("Google sign-in disabled; set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to enable it")
	}
	authSvc := auth.NewService(persistence.Auth(), googleClient, idGen, clock)
	if err := authSvc.ConfigureSessions(cfg.ChatGPTCredentialKey); err != nil {
		return err
	}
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
	routerConfig := httpapi.RouterConfig{
		DownloadDirectory: cfg.DownloadDirectory,
		SpeechSettings:    speechdb.NewSettings(database.Writer()),
		CouchDB:           couch,
		AuthService:       authSvc,
		AIService:         aiService,
		TutorService:      tutor.New(database, aiService),
		Startup:           application.lifecycle.startup, Liveness: application.lifecycle.live, Readiness: readiness, TrustedProxyCIDRs: cfg.TrustedProxyCIDRs,
		ServerID:  serverID,
		Version:   cfg.Version,
		Host:      cfg.PublicBaseURL,
		StartTime: startTime,
		Logger:    application.logger,

		VaultService:    vaultSvc,
		NotesService:    notesSvc,
		PracticeService: practiceSvc,
		Submissions:     submissions,
	}
	if cfg.TTSURL != "" {
		routerConfig.SpeechClient = ttsclient.New(cfg.TTSURL)
	}
	router := httpapi.NewRouter(routerConfig)

	if cfg.Development {
		router = developmentHandler(router, authSvc, cfg.PublicBaseURL)
	}
	httpServer := &http.Server{
		Handler:           telemetry.HTTP(router),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	application.listener = listener
	application.actualPort = tcpAddr.Port
	application.httpServer = httpServer
	application.logger.Info("API initialized", "server_id", serverID, "startup_ms", time.Since(startTime).Milliseconds())
	return nil
}
