package schema_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka/internal/platform/postgres/schema"
	testdb "github.com/aleemkin/reka/internal/testkit/pgtest"
)

func TestVersionGateIsReadOnlyAndRejectsIncompatibleSchemas(t *testing.T) {
	pool, _ := testdb.Open(t)
	ctx := context.Background()
	if err := schema.Require(ctx, pool, "test_schema_migrations", 2); err == nil {
		t.Fatal("absent schema accepted")
	}
	var exists bool
	if err := pool.QueryRowContext(ctx, "SELECT to_regclass('test_schema_migrations') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatal("startup check created schema", err)
	}
	if _, err := pool.ExecContext(ctx, "CREATE TABLE test_schema_migrations(version BIGINT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{1, 2, 3} {
		if _, err := pool.ExecContext(ctx, "TRUNCATE test_schema_migrations"); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.ExecContext(ctx, "INSERT INTO test_schema_migrations VALUES($1)", version); err != nil {
			t.Fatal(err)
		}
		tx, err := pool.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.ExecContext(ctx, "SET TRANSACTION READ ONLY"); err != nil {
			t.Fatal(err)
		}
		err = schema.Require(ctx, tx, "test_schema_migrations", 2)
		_ = tx.Rollback()
		if (err == nil) != (version == 2) {
			t.Fatalf("version %d gate: %v", version, err)
		}
	}
}
