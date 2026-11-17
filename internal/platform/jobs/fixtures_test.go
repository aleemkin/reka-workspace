package jobs

import (
	"context"
	"testing"

	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

type jobFixture struct {
	database db.Database
	repo     *system.JobRepo
	queue    *JobQueue
	runner   *Runner
}

const fixtureVersion = "fixture-v1"

func newJobFixture(t *testing.T) jobFixture {
	t.Helper()
	database := testdb.Open(t)
	repo := system.NewJobRepo(database)
	queue := NewJobQueue(repo, func(_ context.Context, _ *system.JobRepo, job *system.Job) (bool, error) {
		job.TaskVersion = fixtureVersion
		return false, nil
	})
	return jobFixture{database, repo, queue, NewRunner(queue)}
}
