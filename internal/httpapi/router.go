// Package httpapi builds the HTTP routing tree, registers REST handlers, CouchDB reverse proxy, and middleware.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/ai/tutor"
	"github.com/aleemkin/reka/internal/auth"
	"github.com/aleemkin/reka/internal/httpapi/middleware"
	"github.com/aleemkin/reka/internal/httpapi/service"
	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	"github.com/aleemkin/reka/internal/practice"
)

// RouterConfig contains service dependencies and configuration for mounting HTTP routes.
type RouterConfig struct {
	CouchDB           *couchdb.Client
	DownloadDirectory string
	SpeechClient      service.TTSClient
	AIService         *ai.Service
	TutorService      *tutor.Service
	Startup           func(context.Context) error
	Liveness          func(context.Context) error
	Readiness         func(context.Context) error
	TrustedProxyCIDRs []string
	SpeechSettings    service.SpeechSettingsStore
	ServerID          string
	Version           string
	Host              string
	StartTime         time.Time
	Logger            *slog.Logger
	AuthService       *auth.Service
	VaultService      *vault.Service
	NotesService      *notes.Service
	PracticeService   *practice.Service
	Submissions       *practice.Submissions
}

// NewRouter constructs and returns the top-level http.Handler with all routes, proxies, and middleware applied.
func NewRouter(cfg RouterConfig) http.Handler {
	mux := http.NewServeMux()
	registerDownloads(mux, cfg.DownloadDirectory)

	if cfg.AIService != nil {
		RegisterAI(mux, cfg.AIService)
	}

	if cfg.TutorService != nil {
		registerTutor(mux, cfg.TutorService)
	}

	registerHealthRoutes(mux, cfg)
	registerAuthRoutes(mux, cfg.AuthService)
	registerVaultRoutes(mux, cfg.VaultService)
	registerSyncRoutes(mux, cfg.NotesService, cfg.VaultService)
	if cfg.CouchDB != nil && cfg.VaultService != nil {
		proxy := middleware.RequireVaultAccess(cfg.VaultService, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tail := r.PathValue("path")
			if tail != "" {
				tail = "/" + tail
			}
			cfg.CouchDB.Proxy(w, r, r.PathValue("id"), tail)
		}))
		mux.Handle("/api/v1/vaults/{id}/sync", proxy)
		mux.Handle("/api/v1/vaults/{id}/sync/{path...}", proxy)
	}
	RegisterVaultRoutes(mux, cfg.PracticeService, cfg.VaultService)
	RegisterAttemptRoutes(mux, cfg.Submissions)

	speechSvc := service.NewSpeechService(cfg.SpeechSettings, cfg.Submissions, cfg.SpeechClient)
	RegisterReadAloud(mux, speechSvc)

	var handler http.Handler = mux
	handler = middleware.AuthLimits(middleware.AuthLimitsConfig{})(handler)
	handler = middleware.TokenAuth(cfg.AuthService)(handler)
	handler = middleware.CORS()(handler)
	handler = middleware.RequestLogger(cfg.Logger)(handler)
	proxy, err := middleware.TrustedProxy(cfg.TrustedProxyCIDRs)
	if err != nil {
		panic(err)
	}
	handler = proxy(handler)
	handler = middleware.Recovery(cfg.Logger)(handler)

	return handler
}

func registerHealthRoutes(mux *http.ServeMux, cfg RouterConfig) {
	mux.Handle("GET /startupz", Probe(cfg.Startup))
	mux.Handle("GET /livez", Probe(cfg.Liveness))
	mux.Handle("GET /readyz", Probe(cfg.Readiness))
	healthHandler := HealthHandler(
		cfg.ServerID,
		cfg.Version,
		cfg.Host,
		cfg.StartTime,
	)
	mux.Handle("GET /healthz", healthHandler)
	mux.Handle("GET /api/v1/health", healthHandler)
}

func registerAuthRoutes(mux *http.ServeMux, svc *auth.Service) {
	if svc != nil {
		mux.Handle("GET /api/v1/auth/google/login", GoogleLoginHandler(svc))
		mux.Handle("GET /api/v1/auth/google/callback", GoogleCallbackHandler(svc))
		mux.Handle("POST /api/v1/auth/exchange", NativeExchangeHandler(svc))
		mux.Handle("GET /api/v1/auth/me", MeHandler())
		mux.Handle("POST /api/v1/auth/logout", LogoutHandler(svc))
		mux.Handle("GET /api/v1/auth/tokens", ListTokensHandler(svc))
		mux.Handle("POST /api/v1/auth/tokens", CreateTokenHandler(svc))
		mux.Handle("DELETE /api/v1/auth/tokens/{id}", RevokeTokenHandler(svc))
	}
}

func registerVaultRoutes(mux *http.ServeMux, svc *vault.Service) {
	if svc != nil {
		mux.Handle("GET /api/v1/vaults", ListVaultsHandler(svc))
		mux.Handle("GET /api/v1/notes/{id}/content", NoteContentHandler(svc))
		mux.Handle("GET /api/v1/vaults/{id}/concepts", middleware.RequireVaultAccess(svc, ListConceptsHandler(svc)))
		mux.Handle("POST /api/v1/vaults", CreateVaultHandler(svc))
		mux.Handle("GET /api/v1/vaults/{id}", middleware.RequireVaultAccess(svc, GetVaultHandler(svc)))
		mux.Handle("PATCH /api/v1/vaults/{id}/settings", middleware.RequireVaultAccess(svc, UpdateVaultSettingsHandler(svc)))
	}
}

func registerSyncRoutes(mux *http.ServeMux, svc *notes.Service, vs *vault.Service) {
	if svc != nil {
		mux.Handle("GET /api/v1/vaults/{id}/notes", middleware.RequireVaultAccess(vs, ListNotesHandler(svc)))
		mux.Handle("PATCH /api/v1/notes/{id}", PatchNoteHandler(svc))
		mux.Handle("POST /api/v1/notes/{id}/extraction/retry", RetryExtractionHandler(svc))
	}
}
