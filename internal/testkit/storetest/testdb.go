package storetest

import (
	"net/url"
	"os"
	"testing"

	"github.com/aleemkin/reka/internal/platform/postgres"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
	pgtest "github.com/aleemkin/reka/internal/testkit/pgtest"
)

func Open(t testing.TB) db.Database {
	t.Helper()
	database := Unmigrated(t)
	if err := database.Migrate(); err != nil {
		t.Fatal(err)
	}
	return database
}

func Unmigrated(t testing.TB) db.Database {
	t.Helper()
	pool, dsn := pgtest.Open(t)
	_ = pool.Close()
	database, err := postgres.Open(dsn, nil)

	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func Peer(t testing.TB, database db.Database) db.Database {
	t.Helper()
	var peer db.Database
	var err error
	var schema string
	if err = database.Writer().QueryRow("SHOW search_path").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(os.Getenv("REKA_TEST_POSTGRES_DSN"))
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	peer, err = postgres.Open(parsed.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	return peer
}
