package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivertype"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// PrepareJob sets application metadata on a job within the enqueue transaction.
type PrepareJob func(context.Context, *system.JobRepo, *system.Job) (dailyRevival bool, err error)

type JobQueue struct {
	prepare PrepareJob
	client  *river.Client[*sql.Tx]
	Repo    *system.JobRepo
}

func NewJobQueue(r *system.JobRepo, prepare PrepareJob) *JobQueue {
	client, err := river.NewClient(riverdatabasesql.New(r.DB().Writer()), &river.Config{})
	if err != nil {
		panic(err)
	}
	return &JobQueue{client: client, Repo: r, prepare: prepare}
}

func (q *JobQueue) EnqueueTx(ctx context.Context, repo *system.JobRepo, kind string, priority int, payload any, dedupeKey string, delay time.Duration) error {
	if repo.SQLTx() == nil {
		return repo.DB().WriteTx(ctx, func(tx *sql.Tx) error {
			return q.EnqueueTx(ctx, repo.WithTx(tx), kind, priority, payload, dedupeKey, delay)
		})
	}
	if priority < 0 || priority >= len(queueNames) {
		return fmt.Errorf("invalid job priority %d", priority)
	}
	payloadBytes, err := json.Marshal(payload)
	if raw, ok := payload.([]byte); ok {
		payloadBytes = raw
	}
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	job := &system.Job{Kind: kind, Payload: payloadBytes}
	var dailyRevival bool
	if q.prepare != nil {
		dailyRevival, err = q.prepare(ctx, repo, job)
		if err != nil {
			return err
		}
	}
	if parent := CurrentJob(ctx); parent != nil {
		job.TaskVersion = parent.TaskVersion
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	args := workArgs{Task: kind, Payload: payloadBytes, Dedupe: dedupeKey, Tenant: job.TenantID, Configuration: job.AIConfiguration, Version: job.TaskVersion, Trace: carrier, DailyRevival: !userRequested(ctx) && dailyRevival}
	maxAttempts := 3
	if args.DailyRevival {
		maxAttempts = 6
	}
	options := &river.InsertOpts{Queue: queueNames[priority], MaxAttempts: maxAttempts}
	if dedupeKey != "" {
		options.UniqueOpts = river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled}}
	}
	if delay > 0 {
		options.ScheduledAt = time.Now().Add(delay)
	}
	_, err = q.client.InsertTx(ctx, repo.SQLTx(), args, options)
	return err
}

type userRequestKey struct{}

func UserRequested(ctx context.Context) context.Context {
	return context.WithValue(ctx, userRequestKey{}, true)
}

func userRequested(ctx context.Context) bool {
	requested, _ := ctx.Value(userRequestKey{}).(bool)
	return requested
}
