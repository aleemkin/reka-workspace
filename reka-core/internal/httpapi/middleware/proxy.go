package middleware

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// TrustedProxy resolves X-Forwarded-For from right to left only when the direct
// peer is trusted. It never trusts forwarded host/protocol for OAuth or cookies.
func TrustedProxy(cidrs []string) (func(http.Handler) http.Handler, error) {
	var trusted []netip.Prefix
	for _, value := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil {
			return nil, errors.New("invalid trusted proxy CIDR")
		}
		trusted = append(trusted, prefix)
	}
	contains := func(addr netip.Addr) bool {
		addr = addr.Unmap()
		for _, prefix := range trusted {
			if prefix.Contains(addr) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			peer, err := netip.ParseAddr(host)
			if err != nil || !contains(peer) {
				next.ServeHTTP(w, r)
				return
			}
			chain := r.Header.Values("X-Forwarded-For")
			raw := strings.Join(chain, ",")
			if len(raw) > 4096 {
				http.Error(w, "invalid forwarding header", http.StatusBadRequest)
				return
			}
			if raw == "" {
				next.ServeHTTP(w, r)
				return
			}
			parts := strings.Split(raw, ",")
			if len(parts) > 32 {
				http.Error(w, "invalid forwarding header", http.StatusBadRequest)
				return
			}
			current := peer
			for i := len(parts) - 1; i >= 0 && contains(current); i-- {
				candidate, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
				if err != nil {
					http.Error(w, "invalid forwarding header", http.StatusBadRequest)
					return
				}
				current = candidate
			}
			copy := r.Clone(r.Context())
			copy.RemoteAddr = net.JoinHostPort(current.Unmap().String(), "0")
			next.ServeHTTP(w, copy)
		})
	}, nil
}
