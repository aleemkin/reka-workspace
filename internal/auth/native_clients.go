package auth

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
)

// NativeClient configures allowed client IDs and authorized redirect URIs for native apps.
type NativeClient struct {
	ClientID     string   `json:"client_id"`
	RedirectURIs []string `json:"redirect_uris"`
}

// NativeClientRegistry manages allowed native OAuth clients and validated redirect URIs.
type NativeClientRegistry struct {
	mu      sync.RWMutex
	clients map[string]map[string]bool
}

// NewNativeClientRegistry constructs an empty native client registry.
func NewNativeClientRegistry() *NativeClientRegistry {
	return &NativeClientRegistry{
		clients: make(map[string]map[string]bool),
	}
}

// ValidateRedirectURI checks if a redirect URI complies with native OAuth security rules:
// absolute URI, no userinfo/query/fragment, and either hierarchical app URI or loopback HTTP(S).
func ValidateRedirectURI(redirect string) error {
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme == "" || u.Fragment != "" || u.RawQuery != "" || u.User != nil || redirect == "" {
		return fmt.Errorf("native redirect URI must be absolute, without credentials, query, or fragment")
	}
	if u.Opaque != "" || u.Scheme == "file" || (u.Host == "" && u.Path == "") {
		return fmt.Errorf("native redirect URI must use a hierarchical app URI or HTTP(S)")
	}
	if (u.Scheme == "http" || u.Scheme == "https") && u.Host == "" {
		return fmt.Errorf("native HTTP(S) redirect requires a host")
	}
	if u.Scheme == "http" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
		return fmt.Errorf("native HTTP redirect must use loopback IP")
	}
	return nil
}

// SetClients registers client IDs and their authorized redirect URIs.
func (r *NativeClientRegistry) SetClients(clients []NativeClient) error {
	registry := make(map[string]map[string]bool)
	for _, client := range clients {
		clientID := strings.TrimSpace(client.ClientID)
		if clientID == "" || len(client.RedirectURIs) == 0 {
			return fmt.Errorf("native client requires an ID and redirect URIs")
		}
		if _, duplicate := registry[clientID]; duplicate {
			return fmt.Errorf("duplicate native client ID")
		}
		redirects := make(map[string]bool)
		for _, redirect := range client.RedirectURIs {
			if err := ValidateRedirectURI(redirect); err != nil {
				return err
			}
			redirects[redirect] = true
		}
		registry[clientID] = redirects
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.clients = registry
	return nil
}

// IsRegistered reports whether the given client ID and redirect URI combination is authorized.
func (r *NativeClientRegistry) IsRegistered(clientID, redirectURI string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.clients[clientID][redirectURI]
}
