// Package httpapi provides HTTP router configuration and middleware pipelines.
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/httpapi/handlers"
	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/httpapi/middleware"
	"github.com/aleemkin/reka/internal/core/service/ai"
	"github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/service/auth"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/service/vault"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// RouterConfig defines the parameters required to initialize the HTTP API router.
type RouterConfig struct {
	DownloadDirectory string
	AIService         *ai.Service
	Startup           func(context.Context) error
	Liveness          func(context.Context) error
	Readiness         func(context.Context) error
	TrustedProxyCIDRs []string
	Billing           commerce.Backend
	PublicBaseURL     string
	Hosted            bool
	Database          db.Database
	AudioMaxBytes     int64
	AudioConcurrency  int
	AudioPerTenant    int
	ServerID          string
	Version           string
	SPKIPin           string
	Host              string
	StartTime         time.Time
	Logger            *slog.Logger
	AuthService       *auth.Service
	SpeechService     *speech.Service
	ASRURL            string
	VaultService      *vault.Service
	SyncService       *sync.Service
	PracticeService   *practice.Service
	AttemptService    *attempt.Service
}

// NewRouter constructs the root http.Handler multiplexer for the server.
func NewRouter(cfg RouterConfig) http.Handler {
	mux := http.NewServeMux()
	registerDownloads(mux, cfg.DownloadDirectory)

	if cfg.AIService != nil {
		cfg.AIService.Register(mux)
	}

	registerHealthRoutes(mux, cfg)
	registerAuthRoutes(mux, cfg.AuthService)
	registerBillingRoutes(mux, cfg)
	audioLimits := middleware.AudioLimitsWithDatabase(cfg.AudioMaxBytes, cfg.AudioConcurrency, cfg.AudioPerTenant, cfg.Database)
	registerAudioRoutes(mux, cfg, audioLimits)
	registerVaultRoutes(mux, cfg.VaultService)
	registerSyncRoutes(mux, cfg.SyncService, cfg.VaultService)
	registerPracticeRoutes(mux, cfg.PracticeService, cfg.VaultService)
	registerAttemptRoutes(mux, cfg.AttemptService, audioLimits, cfg.Billing)

	var handler http.Handler = mux
	handler = middleware.AuthLimits(middleware.AuthLimitsConfig{})(handler)
	handler = middleware.TokenAuth(cfg.AuthService)(handler)
	handler = middleware.CORS()(handler)
	handler = middleware.RequestLogger(cfg.Logger)(handler)
	proxy, err := middleware.TrustedProxy(cfg.TrustedProxyCIDRs)
	if err != nil {
		panic(err)
	} // configuration is validated before binding
	handler = proxy(handler)
	handler = middleware.Recovery(cfg.Logger)(handler)

	return handler
}

func registerHealthRoutes(mux *http.ServeMux, cfg RouterConfig) {
	if cfg.Hosted {
		cfg.SPKIPin = ""
	}
	mux.Handle("GET /startupz", handlers.Probe(cfg.Startup))
	mux.Handle("GET /livez", handlers.Probe(cfg.Liveness))
	mux.Handle("GET /readyz", handlers.Probe(cfg.Readiness))
	healthHandler := handlers.HealthHandler(
		cfg.ServerID,
		cfg.Version,
		cfg.SPKIPin,
		cfg.Host,
		cfg.StartTime,
	)
	mux.Handle("GET /healthz", healthHandler)
	mux.Handle("GET /api/v1/health", healthHandler)
}

func registerAuthRoutes(mux *http.ServeMux, svc *auth.Service) {
	if svc != nil {
		mux.Handle("GET /api/v1/auth/google/login", handlers.GoogleLoginHandler(svc))
		mux.Handle("GET /api/v1/auth/google/callback", handlers.GoogleCallbackHandler(svc))
		mux.Handle("POST /api/v1/auth/exchange", handlers.NativeExchangeHandler(svc))
		mux.Handle("GET /api/v1/auth/me", handlers.MeHandler())
		mux.Handle("POST /api/v1/auth/logout", handlers.LogoutHandler(svc))
		mux.Handle("GET /api/v1/auth/tokens", handlers.ListTokensHandler(svc))
		mux.Handle("POST /api/v1/auth/tokens", handlers.CreateTokenHandler(svc))
		mux.Handle("DELETE /api/v1/auth/tokens/{id}", handlers.RevokeTokenHandler(svc))
	}
}

func registerAudioRoutes(mux *http.ServeMux, cfg RouterConfig, audioLimits func(http.Handler) http.Handler) {
	if cfg.SpeechService != nil {
		mux.Handle("GET /api/v1/audio/health", handlers.AudioHealthHandler(cfg.SpeechService, cfg.ASRURL))
		if cfg.Hosted {
			mux.HandleFunc("POST /api/v1/audio/transcribe", func(w http.ResponseWriter, r *http.Request) {
				httputil.WriteJSONError(w, http.StatusNotFound, "not found", "")
			})
		} else {
			mux.Handle("POST /api/v1/audio/transcribe", audioLimits(handlers.AudioTranscribeHandler(cfg.SpeechService)))
		}
	}
}

func registerVaultRoutes(mux *http.ServeMux, svc *vault.Service) {
	if svc != nil {
		mux.Handle("GET /api/v1/vaults", handlers.ListVaultsHandler(svc))
		mux.Handle("GET /api/v1/notes/{id}/content", handlers.NoteContentHandler(svc))
		mux.Handle("GET /api/v1/vaults/{id}/concepts", middleware.RequireVaultAccess(svc, handlers.ListConceptsHandler(svc)))
		mux.Handle("POST /api/v1/vaults", handlers.CreateVaultHandler(svc))
		mux.Handle("GET /api/v1/vaults/{id}", middleware.RequireVaultAccess(svc, handlers.GetVaultHandler(svc)))
		mux.Handle("PATCH /api/v1/vaults/{id}/settings", middleware.RequireVaultAccess(svc, handlers.UpdateVaultSettingsHandler(svc)))
	}
}

func registerSyncRoutes(mux *http.ServeMux, svc *sync.Service, vs *vault.Service) {
	if svc != nil {
		mux.Handle("POST /api/v1/vaults/{id}/sync/manifest", middleware.RequireVaultAccess(vs, handlers.SyncManifestHandler(svc)))
		mux.Handle("POST /api/v1/vaults/{id}/sync/notes", middleware.RequireVaultAccess(vs, handlers.SyncNotesHandler(svc)))
		mux.Handle("POST /api/v1/vaults/{id}/notes/rename", middleware.RequireVaultAccess(vs, handlers.RenameNoteHandler(svc)))
		mux.Handle("DELETE /api/v1/vaults/{id}/notes", middleware.RequireVaultAccess(vs, handlers.ArchiveNoteHandler(svc)))
		mux.Handle("GET /api/v1/vaults/{id}/notes", middleware.RequireVaultAccess(vs, handlers.ListNotesHandler(svc)))
		mux.Handle("PATCH /api/v1/notes/{id}", handlers.PatchNoteHandler(svc))
		mux.Handle("POST /api/v1/notes/{id}/extraction/retry", handlers.RetryExtractionHandler(svc))
	}
}

func registerPracticeRoutes(mux *http.ServeMux, svc *practice.Service, vs *vault.Service) {
	if svc != nil {
		mux.Handle("GET /api/v1/vaults/{id}/practice/pending", middleware.RequireVaultAccess(vs, handlers.PendingPracticeHandler(svc)))
		mux.Handle("POST /api/v1/vaults/{id}/practice/acquire", middleware.RequireVaultAccess(vs, handlers.AcquirePracticeHandler(svc)))
		mux.Handle("POST /api/v1/vaults/{id}/practice/{attempt}/recover-upload", middleware.RequireVaultAccess(vs, handlers.RecoverPracticeUploadHandler(svc)))
		mux.Handle("POST /api/v1/vaults/{id}/practice/{attempt}/skip", middleware.RequireVaultAccess(vs, handlers.SkipPracticeHandler(svc)))
		mux.Handle("GET /api/v1/vaults/{id}/practice/summary", middleware.RequireVaultAccess(vs, handlers.GetPracticeSummaryHandler(svc)))
		mux.Handle("GET /api/v1/vaults/{id}/practice/history", middleware.RequireVaultAccess(vs, handlers.GetPracticeHistoryHandler(svc)))
		mux.Handle("GET /api/v1/vaults/{id}/analytics", middleware.RequireVaultAccess(vs, handlers.GetPracticeAnalyticsHandler(svc)))
	}
}

func registerAttemptRoutes(mux *http.ServeMux, svc *attempt.Service, audioLimits func(http.Handler) http.Handler, billing commerce.Backend) {
	if svc != nil {
		limitedUpload := audioLimits(handlers.UploadAudioHandler(svc))
		mux.HandleFunc("POST /api/v1/attempts/{id}/audio", func(w http.ResponseWriter, r *http.Request) {
			admissionCtx, stopAdmission := context.WithTimeout(r.Context(), 2*time.Second)
			_, authErr := svc.AuthorizeAttempt(admissionCtx, r.PathValue("id"))
			stopAdmission()
			if authErr != nil {
				if errors.Is(authErr, context.DeadlineExceeded) {
					w.Header().Set("Retry-After", "2")
					httputil.WriteJSONError(w, 503, "audio admission unavailable", "")
					return
				}
				httputil.WriteServiceError(w, authErr, "attempt not found")
				return
			}
			if billing != nil && billing.Mode() != "off" {
				ctx, release, err := svc.ReserveAudio(r.Context(), r.PathValue("id"), billing)
				if err != nil {
					if errors.Is(err, context.DeadlineExceeded) {
						w.Header().Set("Retry-After", "2")
						httputil.WriteJSONError(w, 503, "billing admission unavailable", "")
					} else if errors.Is(err, attempt.ErrConflict) {
						httputil.WriteJSONError(w, 409, "attempt changed or already submitted", "")
					} else if errors.Is(err, commerce.ErrRecoveryPaused) {
						httputil.WriteJSONError(w, 503, "billing temporarily paused", "")
					} else if errors.Is(err, commerce.ErrBillingRequired) {
						httputil.WriteJSONError(w, 402, "billing_required", "")
					} else if errors.Is(err, commerce.ErrSuspended) {
						httputil.WriteJSONError(w, 403, "billing account suspended", "")
					} else {
						httputil.WriteServiceError(w, err, "attempt not found")
					}
					return
				}
				defer release()
				r = r.WithContext(ctx)
			}
			limitedUpload.ServeHTTP(w, r)
		})
		mux.Handle("GET /api/v1/attempts/{id}/status", handlers.GetAttemptStatusHandler(svc))
		mux.Handle("GET /api/v1/attempts/{id}/evaluation", handlers.GetEvaluationHandler(svc))
		mux.Handle("POST /api/v1/evaluations/{id}/flag", handlers.FlagEvaluationHandler(svc))
	}
}

func registerBillingRoutes(mux *http.ServeMux, cfg RouterConfig) {
	if cfg.Billing == nil || !cfg.Hosted {
		return
	}
	backend := cfg.Billing
	for _, kind := range []string{"prices", "balance", "usage", "payments", "receipts"} {
		mux.Handle("GET /api/v1/billing/"+kind, handlers.BillingAPI(backend, cfg.AuthService, cfg.PublicBaseURL, kind))
	}
	mux.Handle("POST /api/v1/billing/checkouts", handlers.BillingAPI(backend, cfg.AuthService, cfg.PublicBaseURL, "checkout"))
	mux.Handle("POST /api/v1/billing/verify", handlers.BillingAPI(backend, cfg.AuthService, cfg.PublicBaseURL, "verify"))
	mux.Handle("POST /api/v1/billing/razorpay/webhook", handlers.RazorpayWebhook(backend))
	if cfg.AuthService != nil {
		portal := handlers.BillingPortal(backend, cfg.Database, cfg.AuthService, cfg.PublicBaseURL)
		mux.Handle("GET /billing", portal)
		for _, path := range []string{"checkout", "verify", "logout"} {
			mux.Handle("POST /billing/"+path, portal)
		}
	}
}
