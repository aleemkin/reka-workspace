// Package jobs provides the River-based job worker execution runner and lifecycle management.
package jobs

import (
	"context"
	"database/sql"
	"sync"
	"time"

	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/riverqueue/river"
)

// Runner manages the River background client, worker concurrency pools,
// task handlers, and graceful drain/stop lifecycles.
type Runner struct {
	client    *river.Client[*sql.Tx]
	startErr  error
	drainOnce sync.Once
	// Pools holds concurrency for interactive, background, and transcription queues.
	Pools    [3]int
	queue    *JobQueue
	handlers map[string]Handler
	onDead   map[string]DeadHandler
	mu       sync.RWMutex
}

// NewRunner creates a new job runner with default pool sizes (4 interactive, 2 background).
func NewRunner(q *JobQueue) *Runner {
	return &Runner{
		Pools:    [3]int{4, 2},
		queue:    q,
		handlers: make(map[string]Handler),
		onDead:   make(map[string]DeadHandler),
	}
}

// DeadHandler is invoked when a job reaches its max retries or encounters a non-retryable terminal failure.
type DeadHandler func(ctx context.Context, job system.Job)

// OnDead registers a callback invoked when a job of the given task kind permanently fails.
func (r *Runner) OnDead(kind string, h DeadHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onDead[kind] = h
}

// died dispatches a job failure event to registered dead handlers.
func (r *Runner) died(ctx context.Context, job *system.Job) {
	r.mu.RLock()
	h := r.onDead[job.Kind]
	r.mu.RUnlock()
	if h != nil {
		h(ctx, *job)
	}
}

// RegisterHandler binds a job task kind (e.g. "extract_note") to its execution handler.
func (r *Runner) RegisterHandler(kind string, h Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[kind] = h
}

// getHandler retrieves the registered handler for a task kind.
func (r *Runner) getHandler(kind string) Handler {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.handlers[kind]
}

// Start begins job consumption on configured queues.
func (r *Runner) Start(ctx context.Context) { r.startErr = r.startRiver(ctx) }

// Drain signals the River client to finish current in-flight jobs and reject new ones.
func (r *Runner) Drain() {
	r.drainOnce.Do(func() {
		if r.client != nil {
			go r.client.Stop(context.Background())
		}
	})
}

// Stop initiates graceful shutdown, waiting for active jobs to complete.
func (r *Runner) Stop(ctx context.Context) {
	if r.client == nil {
		return
	}
	if err := r.client.Stop(ctx); err != nil {
		cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = r.client.StopAndCancel(cancelCtx)
	}
}

// StartError returns any error encountered during runner startup.
func (r *Runner) StartError() error { return r.startErr }
