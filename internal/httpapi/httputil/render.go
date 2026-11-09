package httputil

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/aleemkin/reka/internal/auth/identity"
)

type StandardErrorResponse struct {
	Error string `json:"error"`

	Details string `json:"details,omitempty"`
}

func WriteServiceError(w http.ResponseWriter, err error, missing string) {
	if errors.Is(err, identity.ErrUnauthenticated) {
		WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
		return
	}
	if errors.Is(err, identity.ErrNotFound) {
		WriteJSONError(w, http.StatusNotFound, missing, "")
		return
	}
	WriteJSONError(w, http.StatusInternalServerError, "request failed", "")
}

func WriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func WriteJSONError(w http.ResponseWriter, status int, err, details string) {
	if details != "" {
		slog.Debug("request diagnostic suppressed", "status", status)
	}
	WriteJSON(w, status, StandardErrorResponse{
		Error:   err,
		Details: "",
	})
}
