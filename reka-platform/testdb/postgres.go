// Package testdb supplies isolated PostgreSQL schemas for integration tests.
package testdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	_ "github.com/jackc/pgx/v5/stdlib"
	"net/url"
	"os"
	"testing"
)

func Open(t testing.TB) (*sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("REKA_TEST_POSTGRES_DSN")
	if dsn == "" {
		dsn = os.Getenv("COMMERCE_TEST_DATABASE_URL")
	}
	if dsn == "" {
		dsn = os.Getenv("LLM_TEST_DATABASE_URL")
	}
	if dsn == "" {
		t.Fatal("REKA_TEST_POSTGRES_DSN is required; run scripts/test-postgres.sh")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	var id [12]byte
	if _, err = rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	schema := "reka_test_" + hex.EncodeToString(id[:])
	if _, err = admin.ExecContext(context.Background(), `CREATE SCHEMA "`+schema+`"`); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`); err != nil {
			t.Errorf("cleaning test schema: %v", err)
		}
		admin.Close()
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	pool, err := sql.Open("pgx", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(4)
	pool.SetMaxIdleConns(2)
	t.Cleanup(func() { pool.Close() })
	return pool, parsed.String()
}
