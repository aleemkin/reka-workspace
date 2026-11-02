package jobs_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

type jobFixture struct {
	database db.Database
	repo     *system.JobRepo
	queue    *jobs.JobQueue
	runner   *jobs.Runner
}

// Each fixture owns a fresh schema. Tests explicitly register and start workers,
// keeping lifecycle, cancellation and independent-runner assertions visible.
func newJobFixture(t *testing.T) jobFixture {
	t.Helper()
	database := testdb.Open(t)
	repo := system.NewJobRepo(database)
	queue := jobs.NewJobQueue(repo)
	return jobFixture{database, repo, queue, jobs.NewRunner(queue)}
}
