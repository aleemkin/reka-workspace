package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/auth"
	"github.com/aleemkin/reka/internal/httpapi/httputil"
	"github.com/aleemkin/reka/internal/httpapi/service"
)

func GoogleLoginHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		query := r.URL.Query()
		if query.Has("client_redirect") || query.Has("redirect_to") {
			httputil.WriteJSONError(w, http.StatusBadRequest, "use redirect_uri with a registered client_id", "")
			return
		}
		loginURL, state, err := authSvc.InitiateLogin(r.Context(), auth.LoginRequest{
			Intent:              query.Get("intent"),
			ClientID:            query.Get("client_id"),
			RedirectURI:         query.Get("redirect_uri"),
			ClientState:         query.Get("client_state"),
			CodeChallenge:       query.Get("code_challenge"),
			CodeChallengeMethod: query.Get("code_challenge_method"),
		})
		if err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "failed to initiate google login", "")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     service.OAuthStateCookie,
			Value:    state,
			Path:     "/",
			MaxAge:   600,
			Secure:   true,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, loginURL, http.StatusFound)
	}
}

func GoogleCallbackHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		code, state := r.URL.Query().Get("code"), r.URL.Query().Get("state")
		cookie, err := r.Cookie(service.OAuthStateCookie)
		if err != nil || !service.ValidateOAuthState(cookie.Value, state) {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid authentication state", "")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     service.OAuthStateCookie,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Secure:   true,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})
		if r.URL.Query().Get("error") != "" || code == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "google authentication failed", "")
			return
		}
		result, err := authSvc.CompleteGoogleLogin(r.Context(), code, state)
		if err != nil {
			slog.WarnContext(r.Context(), "google sign-in failed", "error", err)
			httputil.WriteJSONError(w, http.StatusBadRequest, "authentication failed", "")
			return
		}
		if result.RedirectURI != "" {
			redirectURL, err := service.BuildClientRedirect(result.RedirectURI, result.Code, result.ClientState)
			if err != nil {
				httputil.WriteJSONError(w, http.StatusBadRequest, "authentication failed", "")
				return
			}
			http.Redirect(w, r, redirectURL, http.StatusFound)
			return
		}
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"token": result.Token, "user": result.User})
			return
		}
		service.RenderLoginSuccessHTML(w, result.User.Email, result.User.Name, result.Token)
	}
}

func NativeExchangeHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		var req struct {
			Code        string `json:"code"`
			ClientID    string `json:"client_id"`
			RedirectURI string `json:"redirect_uri"`
			Verifier    string `json:"verifier"`
		}
		if err := httputil.DecodeJSONWithLimit(w, r, &req, 8192); err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				httputil.WriteJSONError(w, http.StatusRequestEntityTooLarge, "authentication payload too large", "")
			} else {
				httputil.WriteJSONError(w, http.StatusBadRequest, "invalid request json", "")
			}
			return
		}
		token, user, err := authSvc.ExchangeNativeCode(r.Context(), req.Code, req.ClientID, req.RedirectURI, req.Verifier)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid or expired authorization code", "")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"token": token, "user": user, "expires_in": 86400})
	}
}
