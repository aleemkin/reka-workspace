package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/practice"
)

// UploadAudioHandler handles POST /api/v1/attempts/{id}/audio via AttemptService.
func UploadAudioHandler(svc *practice.Submissions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		attemptID := r.PathValue("id")
		if _, err := svc.AuthorizeAttempt(r.Context(), attemptID); err != nil {
			httputil.WriteServiceError(w, err, "attempt not found")
			return
		}
		audioBytes, err := httputil.ReadAudio(w, r)
		if err != nil {
			httputil.AudioReadError(w, err)
			return
		}
		if len(audioBytes) == 0 {
			httputil.WriteJSONError(w, http.StatusBadRequest, "empty audio payload", "")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 115*time.Second)
		defer cancel()
		res, err := svc.SubmitAudio(ctx, attemptID, audioBytes)
		if err != nil {
			if errors.Is(err, practice.ErrConflict) {
				httputil.WriteJSONError(w, http.StatusConflict, "attempt changed or already submitted", "")
			} else if errors.Is(err, identity.ErrNotFound) {
				httputil.WriteJSONError(w, http.StatusNotFound, "attempt not found", "")
			} else {
				httputil.AudioProcessError(w, err, r.Context())
			}
			return
		}

		httputil.WriteJSON(w, http.StatusAccepted, res)
	}
}

// GetAttemptStatusHandler handles GET /api/v1/attempts/{id}/status via AttemptService.
func GetAttemptStatusHandler(svc *practice.Submissions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		attemptID := r.PathValue("id")
		timeout := 15 * time.Second
		if r.URL.Query().Get("wait") == "0" {
			timeout = -1
		}
		res, err := svc.GetStatus(r.Context(), attemptID, timeout)
		if err != nil {
			httputil.WriteServiceError(w, err, "attempt not found")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, res)
	}
}

// GetEvaluationHandler handles GET /api/v1/attempts/{id}/evaluation via AttemptService.
func GetEvaluationHandler(svc *practice.Submissions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		attemptID := r.PathValue("id")
		ev, err := svc.GetEvaluationDetails(r.Context(), attemptID)
		if err != nil || ev == nil {
			if err == nil {
				httputil.WriteJSONError(w, http.StatusNotFound, "evaluation not found", "")
			} else {
				httputil.WriteServiceError(w, err, "evaluation not found")
			}
			return
		}
		httputil.WriteJSON(w, http.StatusOK, ev)
	}
}

// FlagEvaluationHandler handles POST /api/v1/evaluations/{id}/flag via AttemptService.
func FlagEvaluationHandler(svc *practice.Submissions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		evalID := r.PathValue("id")
		var req struct {
			Reason string  `json:"reason"`
			Note   *string `json:"note,omitempty"`
		}
		if err := httputil.DecodeJSON(w, r, &req); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		flagID, err := svc.FlagEvaluation(r.Context(), evalID, req.Reason, req.Note)
		if err != nil {
			if errors.Is(err, identity.ErrNotFound) {
				httputil.WriteJSONError(w, http.StatusNotFound, "evaluation not found", "")
			} else {
				httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to record flag", "")
			}
			return
		}

		httputil.WriteJSON(w, http.StatusCreated, map[string]string{
			"status":  "flagged",
			"flag_id": flagID,
		})
	}
}
