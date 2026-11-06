package httpapi

import (
	"errors"
	"net/http"

	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/httpapi/middleware"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	"github.com/aleemkin/reka/internal/practice"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

func RegisterVaultRoutes(mux *http.ServeMux, svc *practice.Service, vs *vault.Service) {
	if svc == nil {
		return
	}
	mux.Handle("GET /api/v1/vaults/{id}/practice/pending", middleware.RequireVaultAccess(vs, pendingHandler(svc)))
	mux.Handle("POST /api/v1/vaults/{id}/practice/acquire", middleware.RequireVaultAccess(vs, acquireHandler(svc)))
	mux.Handle("POST /api/v1/vaults/{id}/practice/{attempt}/skip", middleware.RequireVaultAccess(vs, skipHandler(svc)))
	mux.Handle("GET /api/v1/vaults/{id}/practice/summary", middleware.RequireVaultAccess(vs, summaryHandler(svc)))
	mux.Handle("GET /api/v1/vaults/{id}/practice/history", middleware.RequireVaultAccess(vs, historyHandler(svc)))
	mux.Handle("GET /api/v1/vaults/{id}/analytics", middleware.RequireVaultAccess(vs, analyticsHandler(svc)))
}

func acquireHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req struct {
			NoteIDs []string `json:"note_ids"`
		}
		if err := httputil.DecodeJSON(w, r, &req); err != nil || len(req.NoteIDs) > 100 {
			httputil.WriteJSONError(w, 400, "invalid practice scope", "")
			return
		}
		next, err := ps.GetNextItem(r.Context(), r.PathValue("id"), req.NoteIDs...)
		if err != nil {
			httputil.WriteServiceError(w, err, "practice unavailable")
			return
		}
		code := http.StatusOK
		if next.ScopeConflict {
			code = http.StatusConflict
		}
		httputil.WriteJSON(w, code, next)
	}
}

func skipHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := ps.Skip(r.Context(), r.PathValue("id"), r.PathValue("attempt"))
		if errors.Is(err, practice.ErrBusy) {
			httputil.WriteJSONError(w, 409, "attempt is already submitted or uploading", "")
			return
		}
		if err != nil {
			httputil.WriteServiceError(w, err, "attempt unavailable")
			return
		}
		httputil.WriteJSON(w, 200, map[string]string{"status": "skipped"})
	}
}

func summaryHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		summary, err := ps.GetSummary(r.Context(), vaultID)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to get practice summary", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, summary)
	}
}

func historyHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")

		filter := repository.PracticeHistoryFilter{
			VaultID: vaultID,
			Limit:   httputil.QueryInt(r, "limit", 50),
			Since:   httputil.QueryInt64(r, "since", 0),
			Until:   httputil.QueryInt64(r, "until", 0),
		}

		history, err := ps.GetHistory(r.Context(), filter)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to get practice history", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"reviews": history})
	}
}

func analyticsHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		analytics, err := ps.GetAnalytics(r.Context(), vaultID)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to get vault analytics", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, analytics)
	}
}

func pendingHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q, err := ps.PendingItem(r.Context(), r.PathValue("id"))
		if err != nil {
			httputil.WriteServiceError(w, err, "practice unavailable")
			return
		}
		httputil.WriteJSON(w, 200, q)
	}
}
