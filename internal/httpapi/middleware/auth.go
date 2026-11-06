package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/aleemkin/reka/internal/auth/identity"
	storeAuth "github.com/aleemkin/reka/internal/auth/postgres"
)

type contextKey string

const userContextKey contextKey = "reka_auth_user"

func ContextWithUser(ctx context.Context, u *storeAuth.User) context.Context {
	if u != nil {
		ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: u.ID})
	}
	return context.WithValue(ctx, userContextKey, u)
}

func UserFromContext(ctx context.Context) (*storeAuth.User, bool) {
	u, ok := ctx.Value(userContextKey).(*storeAuth.User)
	return u, ok && u != nil
}

type TokenAuthenticator interface {
	AuthenticateBearerToken(ctx context.Context, token string) (*storeAuth.User, error)
}

// TokenAuth returns middleware that validates Bearer API tokens against the database and injects the authenticated user into context.
func TokenAuth(authenticator TokenAuthenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isExemptPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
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
	switch path {
	case "/downloads/reka.apk", "/downloads/reka-obsidian.zip", "/downloads/SHA256SUMS", "/downloads/release.json":
		return true
	}
	return path == "/startupz" || path == "/livez" || path == "/readyz" || path == "/healthz" ||
		path == "/api/v1/health" ||
		path == "/api/v1/auth/google/login" ||
		path == "/api/v1/auth/google/callback" ||
		path == "/api/v1/auth/exchange"
}
