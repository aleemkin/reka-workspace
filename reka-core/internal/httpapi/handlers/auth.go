package handlers

import (
	"net/http"
	"strings"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
	"github.com/aleemkin/reka-core/internal/httpapi/middleware"
	"github.com/aleemkin/reka-core/internal/service/auth"
)

func authResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

// MeHandler returns the profile of the currently authenticated user.
func MeHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		user, ok := middleware.UserFromContext(r.Context())
		if !ok {
			httputil.WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"user": user,
		})
	}
}

// CreateTokenRequest defines the request body for creating an API token.
type CreateTokenRequest struct {
	Name string `json:"name"`
}

// CreateTokenHandler issues a new named Bearer token for the authenticated user.
func CreateTokenHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		user, ok := middleware.UserFromContext(r.Context())
		if !ok {
			httputil.WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
			return
		}

		var req CreateTokenRequest
		if err := httputil.DecodeJSON(w, r, &req); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			return
		}

		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "Personal API Token"
		}

		rawToken, tokenDetails, err := authSvc.CreateAPIToken(r.Context(), user.ID, name)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to create token", "")
			return
		}

		httputil.WriteJSON(w, http.StatusCreated, map[string]any{
			"token":   rawToken,
			"details": tokenDetails,
		})
	}
}

// ListTokensHandler returns all active tokens for the authenticated user.
func ListTokensHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		user, ok := middleware.UserFromContext(r.Context())
		if !ok {
			httputil.WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
			return
		}

		tokens, err := authSvc.ListTokens(r.Context(), user.ID)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusInternalServerError, "failed to list tokens", "")
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"tokens": tokens,
		})
	}
}

// RevokeTokenHandler revokes a token by ID.
func RevokeTokenHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		user, ok := middleware.UserFromContext(r.Context())
		if !ok {
			httputil.WriteJSONError(w, http.StatusUnauthorized, "unauthorized", "")
			return
		}

		tokenID := r.PathValue("id")
		if tokenID == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "missing token id", "")
			return
		}

		if err := authSvc.RevokeToken(r.Context(), user.ID, tokenID); err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "failed to revoke token", "")
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"status": "revoked",
		})
	}
}

func LogoutHandler(s *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err := s.RevokeBearerToken(r.Context(), raw); err != nil {
			httputil.WriteServiceError(w, err, "session not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
