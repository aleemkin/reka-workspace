package postgres

import (
	"context"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/platform/testdb"
)

// Commerce activation checks the Core schema version this release ships.
func TestActivationExpectsCurrentSchemaVersion(t *testing.T) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	latest := 0
	for _, entry := range entries {
		version, err := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0])
		if err != nil {
			t.Fatal(err)
		}
		latest = max(latest, version)
	}
	if latest != bootstrap.CoreSchemaVersion {
		t.Fatalf("Core schema version %d, activation expects %d", latest, bootstrap.CoreSchemaVersion)
	}
}

func TestNewJobsUseCurrentTaskVersion(t *testing.T) {
	pool, dsn := testdb.Open(t)
	database, err := Open(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err = database.Migrate(); err != nil {
		t.Fatal(err)
	}
	var version string
	if err = pool.QueryRowContext(context.Background(), "SELECT column_default FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='task_version'").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(version, learning.TaskVersion) {
		t.Fatalf("jobs.task_version default %s, want %s", version, learning.TaskVersion)
	}
}
