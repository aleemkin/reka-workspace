package app_test

import (
	"os"
	"testing"

	"github.com/aleemkin/reka/internal/core/app"
	"github.com/aleemkin/reka/internal/core/tlsconfig"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
)

func TestConfigRejectsMalformedLimitsAndUnknownRoles(t *testing.T) {
	hostedEnv(t)
	t.Setenv("AUDIO_CONCURRENCY", "invalid")
	if err := app.DefaultConfig().Validate(); err == nil {
		t.Fatal("silently defaulted invalid concurrency")
	}
	t.Setenv("AUDIO_CONCURRENCY", "2")
	t.Setenv("DATABASE_URL", "postgres://example.invalid/reka")
	t.Setenv("CORE_ROLE", "scheduler")
	if err := app.DefaultConfig().Validate(); err == nil {
		t.Fatal("unknown role accepted")
	}
	for _, role := range []string{app.RoleAPI, app.RoleWorker, app.RoleAll} {
		t.Setenv("CORE_ROLE", role)
		if err := app.DefaultConfig().Validate(); err != nil {
			t.Fatal(role, err)
		}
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
