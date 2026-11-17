package main

import (
	"context"
	"database/sql"
	"testing"

	"github.com/aleemkin/reka/internal/platform/postgres/bootstrap"
	testdb "github.com/aleemkin/reka/internal/testkit/pgtest"
)

func cliDatabase(t *testing.T) {
	t.Helper()
	pool, dsn := testdb.Open(t)
	t.Setenv("DATABASE_URL", dsn)
	ctx := context.Background()
	if err := runMigrate(nil); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.WithLock(ctx, pool, func(conn *sql.Conn) error { return bootstrap.Activate(ctx, conn) }); err != nil {
		t.Fatal(err)
	}
}
