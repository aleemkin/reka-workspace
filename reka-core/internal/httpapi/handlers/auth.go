package handlers

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/aleemkin/reka-core/internal/httpapi/httputil"
	"github.com/aleemkin/reka-core/internal/httpapi/middleware"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/service/auth"
)

const oauthStateCookie = "__Host-reka_oauth_state"

func authResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

// GoogleLoginHandler binds Google state to the browser that began the login.
func GoogleLoginHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		query := r.URL.Query()
		if query.Has("client_redirect") || query.Has("redirect_to") {
			httputil.WriteJSONError(w, http.StatusBadRequest, "legacy redirects are not supported", "")
			return
		}
		loginURL, state, err := authSvc.InitiateLogin(r.Context(), auth.LoginRequest{Intent: query.Get("intent"), ClientID: query.Get("client_id"), RedirectURI: query.Get("redirect_uri"), ClientState: query.Get("client_state"), CodeChallenge: query.Get("code_challenge"), CodeChallengeMethod: query.Get("code_challenge_method")})
		if err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "failed to initiate google login", "")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: state, Path: "/", MaxAge: 600, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, loginURL, http.StatusFound)
	}
}

// GoogleCallbackHandler returns a browser token or a short-lived native authorization code.
func GoogleCallbackHandler(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authResponseHeaders(w)
		code, state := r.URL.Query().Get("code"), r.URL.Query().Get("state")
		cookie, err := r.Cookie(oauthStateCookie)
		if err != nil || len(state) > 128 || len(code) > 4096 || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
			httputil.WriteJSONError(w, http.StatusBadRequest, "invalid authentication state", "")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		if r.URL.Query().Get("error") != "" || code == "" {
			httputil.WriteJSONError(w, http.StatusBadRequest, "google authentication failed", "")
			return
		}
		result, err := authSvc.CompleteGoogleLogin(r.Context(), code, state)
		if err != nil {
			httputil.WriteJSONError(w, http.StatusBadRequest, "authentication failed", "")
			return
		}
		if result.RedirectURI != "" {
			redirect, err := url.Parse(result.RedirectURI)
			if err != nil {
				httputil.WriteJSONError(w, http.StatusBadRequest, "authentication failed", "")
				return
			}
			query := redirect.Query()
			query.Set("code", result.Code)
			query.Set("state", result.ClientState)
			redirect.RawQuery = query.Encode()
			http.Redirect(w, r, redirect.String(), http.StatusFound)
			return
		}
		if result.Intent == "billing" {
			session, csrf, err := authSvc.CreateBrowserSession(identity.WithPrincipal(r.Context(), identity.Principal{UserID: result.User.ID}), result.User.ID)
			if err != nil {
				httputil.WriteJSONError(w, 500, "authentication failed", "")
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "__Host-reka_billing", Value: session, Path: "/", MaxAge: 86400, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			http.SetCookie(w, &http.Cookie{Name: "__Host-reka_billing_csrf", Value: csrf, Path: "/", MaxAge: 86400, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/billing", http.StatusSeeOther)
			return
		}
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"token": result.Token, "user": result.User})
			return
		}
		renderLoginSuccessHTML(w, result.User.Email, result.User.Name, result.User.AvatarURL, result.Token)
	}
}

// NativeExchangeHandler redeems a registered native client's single-use PKCE grant.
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

func renderLoginSuccessHTML(w http.ResponseWriter, email, name, avatarURL, token string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	escapedEmail := html.EscapeString(email)
	escapedName := html.EscapeString(name)
	escapedToken := html.EscapeString(token)
	avatarTag := ""

	htmlContent := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>Reka — Authenticated</title>
  <style>
    body {
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
      background: #0f172a;
      color: #f8fafc;
      display: flex;
      justify-content: center;
      align-items: center;
      min-height: 100vh;
      margin: 0;
      padding: 16px;
    }
    .card {
      background: #1e293b;
      border: 1px solid #334155;
      border-radius: 12px;
      padding: 32px;
      max-width: 480px;
      width: 100%%;
      text-align: center;
      box-shadow: 0 10px 25px -5px rgba(0, 0, 0, 0.5);
    }
    h1 { font-size: 1.5rem; margin-top: 0; margin-bottom: 8px; color: #38bdf8; }
    p { color: #94a3b8; font-size: 0.95rem; margin-bottom: 24px; }
    .token-box {
      background: #090d16;
      border: 1px solid #334155;
      border-radius: 8px;
      padding: 14px;
      font-family: monospace;
      font-size: 0.9rem;
      word-break: break-all;
      user-select: all;
      color: #a5f3fc;
      margin-bottom: 16px;
    }
    button {
      background: #38bdf8;
      color: #0f172a;
      border: none;
      border-radius: 6px;
      padding: 10px 20px;
      font-weight: 600;
      cursor: pointer;
      font-size: 0.9rem;
      transition: background 0.2s;
    }
    button:hover { background: #7dd3fc; }
    .hint { font-size: 0.8rem; color: #64748b; margin-top: 16px; margin-bottom: 0; }
  </style>
</head>
<body>
  <div class="card">
    %s
    <h1>Authenticated with Google</h1>
    <p>Signed in as <strong>%s</strong> (%s)</p>
    <div class="token-box" id="token">%s</div>
    <button onclick="copyToken()">Copy Bearer Token</button>
    <p class="hint">Paste this token into your Obsidian plugin settings or mobile client. You can safely close this window.</p>
  </div>
  <script>
    function copyToken() {
      const text = document.getElementById('token').innerText;
      navigator.clipboard.writeText(text).then(() => {
        const btn = document.querySelector('button');
        btn.innerText = 'Copied!';
        setTimeout(() => btn.innerText = 'Copy Bearer Token', 2000);
      });
    }
  </script>
</body>
</html>`, avatarTag, escapedName, escapedEmail, escapedToken)

	_, _ = w.Write([]byte(htmlContent))
}
