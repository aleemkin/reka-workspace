package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/core/identity"
	storeAuth "github.com/aleemkin/reka/internal/core/store/auth"
)

type contextKey string

const userContextKey contextKey = "reka_auth_user"

// ContextWithUser returns a new Context that carries user u.
func ContextWithUser(ctx context.Context, u *storeAuth.User) context.Context {
	if u != nil {
		ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: u.ID})
	}
	return context.WithValue(ctx, userContextKey, u)
}

// UserFromContext extracts the authenticated User from context, if present.
func UserFromContext(ctx context.Context) (*storeAuth.User, bool) {
	u, ok := ctx.Value(userContextKey).(*storeAuth.User)
	return u, ok && u != nil
}

// TokenAuthenticator defines the interface required by TokenAuth middleware.
type TokenAuthenticator interface {
	AuthenticateBearerToken(ctx context.Context, token string) (*storeAuth.User, error)
}

// TokenAuth validates incoming HTTP requests providing Bearer tokens.
// Server discovery IDs are public and are never bearer credentials.
func TokenAuth(authenticator TokenAuthenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/v1/billing/") || r.URL.Path == "/billing" || strings.HasPrefix(r.URL.Path, "/billing/") {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Referrer-Policy", "no-referrer")
			}
			// Exempt health, discovery, and OAuth login/callback endpoints
			if isExemptPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if authHeader == "" && strings.HasPrefix(r.URL.Path, "/api/v1/billing/") {
				if browser, ok := authenticator.(interface {
					AuthenticateBrowserSession(context.Context, string) (*storeAuth.User, error)
				}); ok {
					if cookie, e := r.Cookie("__Host-reka_billing"); e == nil {
						if user, e := browser.AuthenticateBrowserSession(r.Context(), cookie.Value); e == nil && user != nil {
							next.ServeHTTP(w, r.WithContext(ContextWithUser(r.Context(), user)))
							return
						}
					}
				}
			}
			if authHeader == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"unauthorized: missing authorization header"}`))
				return
			}

			if !strings.HasPrefix(authHeader, "Bearer ") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"unauthorized: invalid authorization scheme, expected Bearer"}`))
				return
			}

			rawToken := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))

			// 1. Try TokenAuthenticator
			if authenticator != nil {
				user, err := authenticator.AuthenticateBearerToken(r.Context(), rawToken)
				if err == nil && user != nil && user.ID != "" {
					ctx := ContextWithUser(r.Context(), user)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized: invalid bearer token"}`))
		})
	}
}

func isExemptPath(path string) bool {
	return path == "/downloads/reka.apk" || path == "/downloads/reka-obsidian.zip" || path == "/downloads/SHA256SUMS" || path == "/downloads/release.json" || path == "/startupz" || path == "/livez" || path == "/readyz" || path == "/billing" || path == "/billing/checkout" || path == "/billing/verify" || path == "/billing/logout" || path == "/api/v1/billing/razorpay/webhook" || path == "/healthz" ||
		path == "/api/v1/health" ||
		path == "/api/v1/audio/health" ||
		path == "/api/v1/auth/google/login" ||
		path == "/api/v1/auth/google/callback" ||
		path == "/api/v1/auth/exchange"
}
