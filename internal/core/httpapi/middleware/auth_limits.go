package middleware

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// AuthLimitsConfig bounds anonymous login work and its in-memory rate state.
type AuthLimitsConfig struct{ PerMinute, PerIPPerMinute, Concurrent, MaxIPs int }

// AuthLimits admits public OAuth operations before any body or database access.
func AuthLimits(config AuthLimitsConfig) func(http.Handler) http.Handler {
	if config.PerMinute <= 0 {
		config.PerMinute = 120
	}
	if config.PerIPPerMinute <= 0 {
		config.PerIPPerMinute = 30
	}
	if config.Concurrent <= 0 {
		config.Concurrent = 4
	}
	if config.MaxIPs <= 0 {
		config.MaxIPs = 1024
	}
	type entry struct {
		minute int64
		count  int
	}
	var mu sync.Mutex
	entries := make(map[string]entry)
	var global entry
	active := 0
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if path != "/api/v1/auth/google/login" && path != "/api/v1/auth/google/callback" && path != "/api/v1/auth/exchange" {
				next.ServeHTTP(w, r)
				return
			}
			address, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				address = r.RemoteAddr
			}
			if len(address) > 256 {
				address = "unknown"
			}
			now := time.Now()
			minute := now.Unix() / 60
			mu.Lock()
			if global.minute != minute {
				global = entry{minute: minute}
			}
			for key, value := range entries {
				if value.minute != minute {
					delete(entries, key)
				}
			}
			value, known := entries[address]
			if value.minute != minute {
				value = entry{minute: minute}
			}
			overloaded := active >= config.Concurrent
			if overloaded || global.count >= config.PerMinute || value.count >= config.PerIPPerMinute || (!known && len(entries) >= config.MaxIPs) {
				mu.Unlock()
				retry := 60 - now.Second()
				if overloaded {
					retry = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Referrer-Policy", "no-referrer")
				http.Error(w, "authentication capacity exhausted", http.StatusTooManyRequests)
				return
			}
			active++
			global.count++
			value.count++
			entries[address] = value
			mu.Unlock()
			defer func() { mu.Lock(); active--; mu.Unlock() }()
			controller := http.NewResponseController(w)
			_ = controller.SetReadDeadline(now.Add(10 * time.Second))
			_ = controller.SetWriteDeadline(now.Add(30 * time.Second))
			defer controller.SetReadDeadline(time.Time{})
			defer controller.SetWriteDeadline(time.Time{})
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
