package app

import (
	"encoding/json"
	"github.com/aleemkin/reka/internal/core/service/auth"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Development login is never registered for a hosted deployment. Config.Validate
// requires every listener/dependency and the public origin to be loopback.
func developmentHandler(next http.Handler, svc *auth.Service, origin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/development" {
			next.ServeHTTP(w, r)
			return
		}
		u, _ := url.Parse(origin)
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || !net.ParseIP(host).IsLoopback() || r.Host != u.Host || r.Method != "POST" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin) {
			http.Error(w, "development login requires same-origin loopback", http.StatusForbidden)
			return
		}
		user, token, err := svc.CreateUserWithToken(r.Context(), "developer@localhost", "Developer", "development", time.Now().Add(24*time.Hour).UnixMilli())
		if err != nil {
			http.Error(w, "development login unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"user": user, "token": token, "expires_in": 86400})
	})
}
