// Package httputil provides common HTTP rendering, JSON decoding, and error response utilities.
package httputil

import (
	"encoding/json"
	"errors"
	"github.com/aleemkin/reka/internal/core/identity"
	"log/slog"
	"net/http"
)

// StandardErrorResponse defines the uniform JSON structure returned on all API error conditions.
type StandardErrorResponse struct {
	// Error provides a concise, human-readable summary of what went wrong.
	Error string `json:"error"`

	// Details contains lower-level technical diagnostics, validation errors, or root cause strings.
	Details string `json:"details,omitempty"`
}

// WriteServiceError distinguishes hidden tenant resources from storage outages.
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

// WriteJSON sends a serialized JSON response with the given HTTP status code and Content-Type header.
func WriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// WriteJSONError sends a standardized error response formatted as JSON conforming to StandardErrorResponse.
func WriteJSONError(w http.ResponseWriter, status int, err, details string) {
	if details != "" {
		slog.Debug("request diagnostic suppressed", "status", status)
	}
	WriteJSON(w, status, StandardErrorResponse{
		Error:   err,
		Details: "",
	})
}
