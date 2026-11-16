package handlers

import (
	"errors"
	"net/http"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/service/practice"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// AcquirePracticeHandler resumes the pending question or creates one under the vault lock.
func AcquirePracticeHandler(ps *practice.Service) http.HandlerFunc {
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
func SkipPracticeHandler(ps *practice.Service) http.HandlerFunc {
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

// GetPracticeSummaryHandler handles GET /api/v1/vaults/{id}/practice/summary.
func GetPracticeSummaryHandler(ps *practice.Service) http.HandlerFunc {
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

// GetPracticeHistoryHandler handles GET /api/v1/vaults/{id}/practice/history.
func GetPracticeHistoryHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")

		filter := storepractice.PracticeHistoryFilter{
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

// GetPracticeAnalyticsHandler handles GET /api/v1/vaults/{id}/analytics.
func GetPracticeAnalyticsHandler(ps *practice.Service) http.HandlerFunc {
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

func RecoverPracticeUploadHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := ps.RecoverUpload(r.Context(), r.PathValue("id"), r.PathValue("attempt"))
		if errors.Is(err, practice.ErrBusy) {
			httputil.WriteJSONError(w, 409, "upload accepted, active, or awaiting the ten-minute recovery window", "")
			return
		}
		if err != nil {
			httputil.WriteServiceError(w, err, "attempt unavailable")
			return
		}
		httputil.WriteJSON(w, 200, map[string]string{"status": "retry_allowed"})
	}
}

func PendingPracticeHandler(ps *practice.Service) http.HandlerFunc {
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
