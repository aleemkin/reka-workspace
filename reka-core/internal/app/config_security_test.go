package app_test

import (
	"os"
	"testing"

	"github.com/aleemkin/reka-core/internal/app"
	"github.com/aleemkin/reka-core/internal/tlsconfig"
	"github.com/aleemkin/reka-platform/transport/testkit"
)

func TestConfigRejectsMalformedLimitsAndMissingHostedModels(t *testing.T) {
	hostedEnv(t)
	t.Setenv("DEPLOYMENT_MODE", "local")
	t.Setenv("AUDIO_CONCURRENCY", "invalid")
	if err := app.DefaultConfig().Validate(); err == nil {
		t.Fatal("silently defaulted invalid concurrency")
	}
	t.Setenv("AUDIO_CONCURRENCY", "2")
	t.Setenv("DEPLOYMENT_MODE", "hosted")
	t.Setenv("DATABASE_URL", "postgres://example.invalid/reka")
	t.Setenv("STARTER_MODEL", "")
	t.Setenv("BALANCED_MODEL", "")
	t.Setenv("FLAGSHIP_MODEL", "")
	if err := app.DefaultConfig().Validate(); err == nil {
		t.Fatal("hosted models silently inherited mutable local defaults")
	}
	t.Setenv("STARTER_MODEL", "starter")
	t.Setenv("BALANCED_MODEL", "balanced")
	t.Setenv("FLAGSHIP_MODEL", "flagship")
	if err := app.DefaultConfig().Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestOperatorTLSCertificate(t *testing.T) {
	pki := testkit.New(t)
	pki.Role("core")
	loaded, err := tlsconfig.LoadTLS(os.Getenv("RPC_CERT_FILE"), os.Getenv("RPC_KEY_FILE"))
	if err != nil || loaded.SPKIPin == "" {
		t.Fatal("operator TLS identity unavailable", err)
	}
	cfg := app.DefaultConfig()
	cfg.TLSCertFile = "only-cert"
	if cfg.Validate() == nil {
		t.Fatal("accepted incomplete TLS configuration")
	}
}
