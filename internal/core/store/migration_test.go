package store_test

import (
	"sync"
	"testing"

	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

func TestIndependentDatabaseMigrationStartup(t *testing.T) {
	first := testdb.Unmigrated(t)
	second := testdb.Peer(t, first)
	var group sync.WaitGroup
	errors := make(chan error, 2)
	for _, database := range []db.Database{first, second} {
		group.Add(1)
		go func() { defer group.Done(); errors <- database.Migrate() }()
	}
	group.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	// Re-running migrations is safe after the competing startup writers finish.
	if err := first.Migrate(); err != nil {
		t.Fatal(err)
	}
	{
		var count int
		if err := first.Reader().QueryRow("SELECT count(*) FROM reka_schema_migrations").Scan(&count); err != nil || count != bootstrap.CoreSchemaVersion {
			t.Fatalf("migration ledger: %d %v", count, err)
		}
		if _, err := first.Writer().Exec("INSERT INTO reka_schema_migrations(version,applied_at) VALUES(999,0)"); err != nil {
			t.Fatal(err)
		}
		if err := second.Migrate(); err == nil {
			t.Fatal("future PostgreSQL schema accepted")
		}
	}
}
