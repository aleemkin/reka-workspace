package main

import (
	"context"
	"database/sql"
	"testing"

	"github.com/aleemkin/reka-commerce/bootstrap"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/speechquota"
	"github.com/aleemkin/reka-platform/testdb"
)

func serverEnv(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/reka", "PUBLIC_BASE_URL": "https://reka.example", "TLS_CERT_FILE": "cert", "TLS_KEY_FILE": "key", "LLM_RPC_TARGET": "llm:9091", "WHISPER_RPC_TARGET": "whisper:9092", "COMMERCE_RPC_TARGET": "commerce:9093", "STARTER_MODEL": "starter", "BALANCED_MODEL": "balanced", "FLAGSHIP_MODEL": "flagship"} {
		t.Setenv(key, value)
	}
}
func TestParseServerFlagsDefault(t *testing.T) {
	serverEnv(t)
	cfg, err := parseServerFlags(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPSAddr != ":8443" || cfg.FFmpegPath != "ffmpeg" {
		t.Fatal("hosted defaults changed")
	}
}
func TestParseServerFlagsCustom(t *testing.T) {
	serverEnv(t)
	cfg, err := parseServerFlags([]string{"--https-addr", "127.0.0.1:0", "--server-id", "test-node", "--ffmpeg-path", "/usr/bin/ffmpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPSAddr != "127.0.0.1:0" || cfg.ServerID != "test-node" || cfg.FFmpegPath != "/usr/bin/ffmpeg" {
		t.Fatal("custom flags ignored")
	}
}
func TestRetiredLocalFlagsRejected(t *testing.T) {
	serverEnv(t)
	for _, flag := range []string{"--whisper-socket", "--llm-socket", "--signaling-url"} {
		if _, err := parseServerFlags([]string{flag, "/tmp/retired"}); err == nil {
			t.Fatal("retired flag accepted", flag)
		}
	}
}
func cliDatabase(t *testing.T) {
	t.Helper()
	pool, dsn := testdb.Open(t)
	t.Setenv("DATABASE_URL", dsn)
	ctx := context.Background()
	if err := runDBCommand([]string{"migrate"}); err != nil {
		t.Fatal(err)
	}
	for _, migrate := range []func(context.Context, *sql.DB) error{migrations.Apply, quota.Migrate, speechquota.Migrate} {
		if err := migrate(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	if err := bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) }); err != nil {
		t.Fatal(err)
	}
}
func TestTokenCLI(t *testing.T) {
	cliDatabase(t)
	tmp := t.TempDir()
	for _, command := range []string{"create", "list"} {
		args := []string{command, "--data", tmp, "--user", "cli@test.local"}
		if command == "create" {
			args = append(args, "--name", "CLI")
		}
		if err := runTokenCommand(args); err != nil {
			t.Fatal(err)
		}
	}
}
