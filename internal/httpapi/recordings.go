package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/practice"
)

func RegisterAttemptRoutes(mux *http.ServeMux, svc *practice.Submissions) {
	if svc == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/attempts/{id}/recording", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, err := svc.AuthorizeAttempt(r.Context(), r.PathValue("id")); writeRecordingError(w, err) {
			return
		}
		var request struct {
			Size   int64  `json:"size"`
			Digest string `json:"sha256"`
		}
		if err := httputil.DecodeJSONWithLimit(w, r, &request, 4096); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid recording request", "")
			return
		}
		grant, err := svc.AuthorizeUpload(r.Context(), r.PathValue("id"), request.Size, request.Digest)
		if writeRecordingError(w, err) {
			return
		}
		httputil.WriteJSON(w, http.StatusOK, grant)
	})
	mux.HandleFunc("POST /api/v1/attempts/{id}/recording/confirm", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, err := svc.AuthorizeAttempt(r.Context(), r.PathValue("id")); writeRecordingError(w, err) {
			return
		}
		var request struct {
			Key string `json:"key"`
		}
		if err := httputil.DecodeJSONWithLimit(w, r, &request, 4096); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid confirmation request", "")
			return
		}
		result, err := svc.ConfirmUpload(r.Context(), r.PathValue("id"), request.Key)
		if !writeRecordingError(w, err) {
			httputil.WriteJSON(w, http.StatusAccepted, result)
		}
	})
	mux.HandleFunc("POST /api/v1/attempts/{id}/recording/retry", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !writeRecordingError(w, svc.RetryRecording(r.Context(), r.PathValue("id"))) {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.Handle("GET /api/v1/attempts/{id}/status", statusHandler(svc))
	mux.Handle("GET /api/v1/attempts/{id}/evaluation", evaluationHandler(svc))
	mux.Handle("POST /api/v1/evaluations/{id}/flag", flagEvaluationHandler(svc))
}

func writeRecordingError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, practice.ErrUploadLimit):
		httputil.WriteJSONError(w, http.StatusTooManyRequests, "too many outstanding uploads", "recording_upload_limit")
	case errors.Is(err, practice.ErrRecordingInvalid):
		httputil.WriteJSONError(w, http.StatusBadRequest, "invalid recording", "recording_invalid")
	case errors.Is(err, practice.ErrRecordingPending):
		httputil.WriteJSONError(w, http.StatusConflict, "recording is not available yet", "recording_pending")
	case errors.Is(err, practice.ErrConflict):
		httputil.WriteJSONError(w, http.StatusConflict, "attempt changed or already submitted", "recording_conflict")
	case errors.Is(err, identity.ErrNotFound):
		httputil.WriteJSONError(w, http.StatusNotFound, "attempt not found", "")
	default:
		httputil.WriteServiceError(w, err, "attempt not found")
	}
	return true
}

func statusHandler(svc *practice.Submissions) http.HandlerFunc {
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

func evaluationHandler(svc *practice.Submissions) http.HandlerFunc {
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

func flagEvaluationHandler(svc *practice.Submissions) http.HandlerFunc {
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
