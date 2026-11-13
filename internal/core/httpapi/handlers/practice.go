package handlers

import (
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/service/practice"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// StartPracticeHandler handles POST /api/v1/vaults/{id}/practice/start.
func StartPracticeHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		var req practice.StartPracticeRequest
		if r.Body != nil && r.ContentLength > 0 {
			_ = httputil.DecodeJSON(w, r, &req)
		}
		req.VaultID = vaultID

		res, err := ps.StartSession(r.Context(), req)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to start practice session", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, res)
	}
}

// GetNextPracticeHandler handles GET /api/v1/vaults/{id}/practice/next.
func GetNextPracticeHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		var noteIDs []string
		if raw := r.URL.Query().Get("note_ids"); raw != "" {
			noteIDs = strings.Split(raw, ",")
			if len(noteIDs) > 100 {
				httputil.WriteJSONError(w, 400, "too many note IDs", "")
				return
			}
		}
		next, err := ps.GetNextConceptItem(r.Context(), vaultID, r.URL.Query().Get("concept_id"), noteIDs...)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to get next practice item", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, next)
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

// FinishPracticeHandler handles POST /api/v1/vaults/{id}/practice/finish.
func FinishPracticeHandler(ps *practice.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vaultID := r.PathValue("id")
		if err := ps.FinishSession(r.Context(), vaultID); err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to finish practice session", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "finished"})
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
