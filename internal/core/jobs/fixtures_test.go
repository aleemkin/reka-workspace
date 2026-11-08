package jobs

import (
	"testing"

	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

type jobFixture struct {
	database db.Database
	repo     *system.JobRepo
	queue    *JobQueue
	runner   *Runner
}

// Each fixture owns a fresh schema. Tests explicitly register and start workers,
// keeping lifecycle, cancellation and independent-runner assertions visible.
func newJobFixture(t *testing.T) jobFixture {
	t.Helper()
	database := testdb.Open(t)
	repo := system.NewJobRepo(database)
	queue := NewJobQueue(repo)
	return jobFixture{database, repo, queue, NewRunner(queue)}
}
