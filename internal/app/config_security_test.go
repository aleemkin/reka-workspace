package app_test

import (
	"testing"

	"github.com/aleemkin/reka/internal/app"
)

func TestConfigRejectsMalformedLimits(t *testing.T) {
	hostedEnv(t)
	t.Setenv("AUDIO_CONCURRENCY", "invalid")
	if err := app.DefaultConfig().Validate(); err == nil {
		t.Fatal("silently defaulted invalid concurrency")
	}

}

func TestConfigRequiresPersistentChatGPTKey(t *testing.T) {
	hostedEnv(t)
	for _, key := range []string{"", "not-base64", "c2hvcnQ="} {
		t.Setenv("CHATGPT_CREDENTIAL_KEY", key)
		if app.DefaultConfig().Validate() == nil {
			t.Fatal("missing or invalid ChatGPT key accepted")
		}
	}
}

func TestPublicOriginAndDevelopmentListenerBoundary(t *testing.T) {
	hostedEnv(t)
	for _, tc := range []struct {
		name, origin, address string
		development, valid    bool
	}{
		{"public HTTPS", "https://reka.example", ":8080", false, true},
		{"public HTTP", "http://reka.example", ":8080", false, false},
		{"production loopback HTTP", "http://localhost:8080", "127.0.0.1:8080", false, false},
		{"development HTTP", "http://localhost:8080", "127.0.0.1:8080", true, true},
		{"development IPv6", "http://[::1]:8080", "[::1]:8080", true, true},
		{"development exposed listener", "http://localhost:8080", ":8080", true, false},
		{"development remote origin", "https://reka.example", "127.0.0.1:8080", true, false},
		{"origin credentials", "https://user@reka.example", ":8080", false, false},
		{"origin path", "https://reka.example/api", ":8080", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := app.DefaultConfig()
			cfg.Development, cfg.PublicBaseURL, cfg.HTTPAddr = tc.development, tc.origin, tc.address
			if err := cfg.Validate(); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func TestHTTPListenerConfiguration(t *testing.T) {
	hostedEnv(t)
	t.Setenv("HTTP_ADDR", "127.0.0.1:8090")
	if cfg := app.DefaultConfig(); cfg.HTTPAddr != "127.0.0.1:8090" {
		t.Fatalf("HTTP_ADDR ignored: %q", cfg.HTTPAddr)
	}
	cfg, err := app.ParseServerFlags(app.RoleAPI, []string{"--http-addr", "127.0.0.1:0"})
	if err != nil || cfg.HTTPAddr != "127.0.0.1:0" {
		t.Fatalf("HTTP listener flag: %+v, %v", cfg, err)
	}
}
