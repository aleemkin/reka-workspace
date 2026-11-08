package main

import (
	"context"
	"database/sql"
	"testing"

	"github.com/aleemkin/reka/internal/commerce/bootstrap"
	"github.com/aleemkin/reka/internal/commerce/migrations"
	"github.com/aleemkin/reka/internal/core/app"
	"github.com/aleemkin/reka/internal/platform/testdb"
)

func serverEnv(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/reka", "PUBLIC_BASE_URL": "https://reka.example", "TLS_CERT_FILE": "cert", "TLS_KEY_FILE": "key", "INFERENCE_RPC_TARGET": "inference:9091", "COMMERCE_RPC_TARGET": "commerce:9093"} {
		t.Setenv(key, value)
	}
}
func TestParseServerFlagsDefault(t *testing.T) {
	serverEnv(t)
	cfg, err := parseServerFlags(app.RoleAll, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPSAddr != ":8443" || cfg.FFmpegPath != "ffmpeg" {
		t.Fatal("hosted defaults changed")
	}
}
func TestParseServerFlagsCustom(t *testing.T) {
	serverEnv(t)
	cfg, err := parseServerFlags(app.RoleAll, []string{"--https-addr", "127.0.0.1:0", "--server-id", "test-node", "--ffmpeg-path", "/usr/bin/ffmpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPSAddr != "127.0.0.1:0" || cfg.ServerID != "test-node" || cfg.FFmpegPath != "/usr/bin/ffmpeg" {
		t.Fatal("custom flags ignored")
	}
}
func TestWorkerRoleDoesNotRequireHTTPS(t *testing.T) {
	serverEnv(t)
	t.Setenv("TLS_CERT_FILE", "")
	t.Setenv("PUBLIC_BASE_URL", "")
	if _, err := parseServerFlags(app.RoleWorker, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := parseServerFlags(app.RoleAPI, nil); err == nil {
		t.Fatal("API started without TLS")
	}
}
func TestUnknownCommandRejected(t *testing.T) {
	for _, args := range [][]string{nil, {"server"}, {"db", "migrate"}} {
		if err := run(args); err == nil {
			t.Fatalf("%v accepted", args)
		}
	}
}
func cliDatabase(t *testing.T) {
	t.Helper()
	pool, dsn := testdb.Open(t)
	t.Setenv("DATABASE_URL", dsn)
	ctx := context.Background()
	if err := runMigrate(nil); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) }); err != nil {
		t.Fatal(err)
	}
}
func TestTokenCLI(t *testing.T) {
	cliDatabase(t)
	for _, command := range []string{"create", "list"} {
		args := []string{command, "--user", "cli@test.local"}
		if command == "create" {
			args = append(args, "--name", "CLI")
		}
		if err := runTokenCommand(args); err != nil {
			t.Fatal(err)
		}
	}
}
