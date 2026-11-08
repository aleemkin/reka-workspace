package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/commerce/migrations"
	"github.com/aleemkin/reka/internal/platform/testdb"
)

// A separate process must register its own SQL driver; test helpers cannot do it
// on behalf of the production binary.
func TestStandaloneMigration(t *testing.T) {
	database, dsn := testdb.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	binary := filepath.Join(t.TempDir(), "reka-commerce")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build standalone binary: %v\n%s", err, out)
	}
	t.Setenv("DATABASE_URL", dsn)
	for range 2 {
		command := exec.CommandContext(ctx, binary, "migrate")
		command.Env = os.Environ()
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("standalone migration: %v\n%s", err, out)
		}
	}
	var version int
	if err := database.QueryRowContext(ctx, "SELECT MAX(version) FROM commerce_schema_migrations").Scan(&version); err != nil || version != migrations.Version {
		t.Fatalf("migration version = %d, error = %v", version, err)
	}
}
