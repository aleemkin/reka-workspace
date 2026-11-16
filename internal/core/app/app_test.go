package app_test

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/app"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/core/store/postgres"
	learningtestkit "github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
	"github.com/aleemkin/reka/internal/platform/testdb"
	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
)

func hostedEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CHATGPT_CREDENTIAL_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/reka", "PUBLIC_BASE_URL": "https://reka.example", "TLS_CERT_FILE": "cert", "TLS_KEY_FILE": "key", "INFERENCE_RPC_TARGET": "inference:9091"} {
		t.Setenv(key, value)
	}
}
func TestDefaultConfig(t *testing.T) {
	hostedEnv(t)
	t.Setenv("SERVER_ID", "test-server")
	cfg := app.DefaultConfig()
	if cfg.HTTPSAddr != ":8443" || cfg.ServerID != "test-server" {
		t.Fatal("hosted defaults lost")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestAppLifecycle(t *testing.T) {
	hostedEnv(t)
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	probeAddr := probe.Addr().String()
	defer probe.Close()
	t.Setenv("PROBE_ADDR", probeAddr)
	ctx := context.Background()
	pool, dsn := testdb.Open(t)
	database, err := postgres.Open(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err = database.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err = migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err = bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) }); err != nil {
		t.Fatal(err)
	}
	source := learningtestkit.NewLearning(t, database).BuildConcept()
	if _, err = pool.Exec(`INSERT INTO chat_threads(id,user_id,concept_id,context,created_at,expires_at) VALUES('expired',$1,$2,'private',1,2),('current',$1,$2,'keep',1,$3)`, source.User.ID, source.Concept.ID, time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	pki := testkit.New(t)
	pki.Role("core")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, _, err := transport.NewServer("core")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	accounts := t.TempDir() + "/accounts.json"
	if err := os.WriteFile(accounts, []byte(`[{"name":"test","accountId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","weight":1}]`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKERS_AI_ACCOUNTS_FILE", accounts)
	t.Setenv("BILLING_MODE", "off")
	cfg := app.DefaultConfig()
	cfg.DatabaseURL = dsn
	cfg.HTTPSAddr = "127.0.0.1:0"
	cfg.TLSCertFile = os.Getenv("RPC_CERT_FILE")
	cfg.TLSKeyFile = os.Getenv("RPC_KEY_FILE")
	cfg.AdmissionListen = "127.0.0.1:0"
	cfg.InferenceRPCTarget = listener.Addr().String()
	cfg.LLMProvider = fakes.NewFakeProvider()
	application, err := app.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if application.Port() < 1 || application.ServerID() == "" || application.SPKIPin() == "" {
		t.Fatal("listener or identity absent")
	}
	probe.Close()
	if err = application.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var expired, current int
		if err = pool.QueryRow(`SELECT count(*) FILTER (WHERE id='expired'),count(*) FILTER (WHERE id='current') FROM chat_threads`).Scan(&expired, &current); err != nil {
			t.Fatal(err)
		}
		if current != 1 {
			t.Fatal("maintenance removed current chat")
		}
		if expired == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("runtime did not start AI expiry maintenance")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, path := range []string{"/livez", "/readyz"} {
		response, err := http.Get("http://" + probeAddr + path)
		if err != nil {
			t.Fatal("internal HTTP probe", err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("probe %s returned %d", path, response.StatusCode)
		}
	}
	stop, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = application.Stop(stop); err != nil {
		t.Fatal(err)
	}
}
func TestAppRequiresHostedDependencies(t *testing.T) {
	hostedEnv(t)
	for _, change := range []func(*app.Config){func(c *app.Config) { c.DatabaseURL = "local.db" }, func(c *app.Config) { c.TLSKeyFile = "" }, func(c *app.Config) { c.InferenceRPCTarget = "/tmp/inference.sock" }, func(c *app.Config) { c.Role = "scheduler" }} {
		cfg := app.DefaultConfig()
		change(&cfg)
		if _, err := app.New(cfg, nil); err == nil {
			t.Fatal("invalid hosted configuration accepted")
		}
	}
}
