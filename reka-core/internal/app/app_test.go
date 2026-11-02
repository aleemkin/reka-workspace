package app_test

import (
	"context"
	"database/sql"
	"net"
	"os"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/bootstrap"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/rpcserver"
	"github.com/aleemkin/reka-commerce/speechquota"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-core/internal/app"
	"github.com/aleemkin/reka-core/internal/store/postgres"
	"github.com/aleemkin/reka-core/internal/testkit/fakes"
	"github.com/aleemkin/reka-platform/testdb"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
)

func hostedEnv(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/reka", "PUBLIC_BASE_URL": "https://reka.example", "TLS_CERT_FILE": "cert", "TLS_KEY_FILE": "key", "LLM_RPC_TARGET": "llm:9091", "WHISPER_RPC_TARGET": "whisper:9092", "COMMERCE_RPC_TARGET": "commerce:9093", "STARTER_MODEL": "starter", "BALANCED_MODEL": "balanced", "FLAGSHIP_MODEL": "flagship"} {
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
	for _, migrate := range []func(context.Context, *sql.DB) error{migrations.Apply, quota.Migrate, speechquota.Migrate} {
		if err = migrate(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	if err = bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) }); err != nil {
		t.Fatal(err)
	}
	engine, err := commerce.New(ctx, pool, commerce.Config{Mode: commerce.ModeOff})
	if err != nil {
		t.Fatal(err)
	}
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core")
	if err != nil {
		t.Fatal(err)
	}
	pb.RegisterCommerceServer(server, &rpcserver.Server{Engine: engine})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	pki.Role("core")
	cfg := app.DefaultConfig()
	cfg.DatabaseURL = dsn
	cfg.DataDir = t.TempDir()
	cfg.HTTPSAddr = "127.0.0.1:0"
	cfg.TLSCertFile = os.Getenv("RPC_CERT_FILE")
	cfg.TLSKeyFile = os.Getenv("RPC_KEY_FILE")
	cfg.CommerceRPCTarget = listener.Addr().String()
	cfg.WhisperRPCTarget = listener.Addr().String()
	cfg.LLMProvider = fakes.NewFakeProvider()
	application, err := app.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if application.Port() < 1 || application.ServerID() == "" || application.SPKIPin() == "" {
		t.Fatal("listener or identity absent")
	}
	if err = application.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stop, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = application.Stop(stop); err != nil {
		t.Fatal(err)
	}
}
func TestAppRequiresHostedDependencies(t *testing.T) {
	hostedEnv(t)
	for _, change := range []func(*app.Config){func(c *app.Config) { c.DatabaseURL = "local.db" }, func(c *app.Config) { c.TLSKeyFile = "" }, func(c *app.Config) { c.LLMRPCTarget = "/tmp/llm.sock" }, func(c *app.Config) { c.CommerceRPCTarget = "" }} {
		cfg := app.DefaultConfig()
		change(&cfg)
		if _, err := app.New(cfg, nil); err == nil {
			t.Fatal("invalid hosted configuration accepted")
		}
	}
}
