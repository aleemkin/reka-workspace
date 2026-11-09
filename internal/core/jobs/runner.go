package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/core/store/system"
)

// Runner manages partitioned pools of worker goroutines, handling distributed leases,
// periodic heartbeats, exponential retry backoff, and graceful draining.
type Runner struct {
	workCtx    context.Context
	workCancel context.CancelFunc
	AudioLimit int
	Pools      [3]int
	Fair       bool
	queue      *JobQueue          // Backing queue and notification channel
	handlers   map[string]Handler // Map of job kind -> execution handler
	onDead     map[string]DeadHandler
	mu         sync.RWMutex       // Guards handlers map
	wg         sync.WaitGroup     // Coordinates worker goroutine shutdown
	cancel     context.CancelFunc // Stops claims and maintenance on shutdown
}

// NewRunner initializes a worker Runner tied to the specified JobQueue.
func NewRunner(q *JobQueue) *Runner {
	return &Runner{
		Pools:    [3]int{4, 2, 1},
		queue:    q,
		handlers: make(map[string]Handler),
		onDead:   make(map[string]DeadHandler),
	}
}

// DeadHandler runs after a job of its kind finally fails, so the domain can
// record the failure. It must be idempotent and must not enqueue the job again.
type DeadHandler func(ctx context.Context, job system.Job)

// OnDead registers the handler called when a job of kind becomes dead.
func (r *Runner) OnDead(kind string, h DeadHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onDead[kind] = h
}

func (r *Runner) died(ctx context.Context, job *system.Job) {
	r.mu.RLock()
	h := r.onDead[job.Kind]
	r.mu.RUnlock()
	if h != nil {
		h(ctx, *job)
	}
}

// reclaim requeues jobs whose leases expired and reports those that died.
func (r *Runner) reclaim(ctx context.Context) error {
	now := time.Now()
	dead, err := r.queue.Repo.ReclaimExpiredLeases(ctx, now.UnixMilli(), NextRevival(now))
	for i := range dead {
		r.died(ctx, &dead[i])
	}
	return err
}

// RegisterHandler binds an execution callback function to a named job kind.
func (r *Runner) RegisterHandler(kind string, h Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[kind] = h
}

// getHandler returns the registered handler for the given job kind (thread-safe).
func (r *Runner) getHandler(kind string) Handler {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.handlers[kind]
}

// Start bootstraps the worker pools and begins asynchronous job processing:
//  1. Reclaims any expired running jobs from previous process crashes (setting status back to 'queued').
//  2. Launches dedicated worker goroutines across 3 distinct priority tiers:
//     - Priority 0 (interactive): 4 workers (transcription, answer grading).
//     - Priority 1 (background): 2 workers (concept extraction, question generation).
//     - Priority 2 (maintenance): 1 worker (background sweeps and backups).
func (r *Runner) Start(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	r.workCtx, r.workCancel = context.WithCancel(ctx)

	if err := r.reclaim(runCtx); err != nil {
		slog.Error("Failed to reclaim leases on startup", "error", err)
	}

	r.wg.Add(1)
	go r.reclaimLoop(runCtx)

	// Priority 0 (interactive) - 4 workers for low-latency feedback
	for i := 0; i < r.Pools[0]; i++ {
		r.wg.Add(1)
		go r.workerLoop(runCtx, fmt.Sprintf("interactive-%d", i), 0)
	}
	// Priority 1 (background) - 2 workers for bulk note extraction & question gen
	for i := 0; i < r.Pools[1]; i++ {
		r.wg.Add(1)
		go r.workerLoop(runCtx, fmt.Sprintf("background-%d", i), 1)
	}
	// Priority 2 (maintenance) - 1 worker for maintenance
	for i := 0; i < r.Pools[2]; i++ {
		r.wg.Add(1)
		go r.workerLoop(runCtx, fmt.Sprintf("maint-%d", i), 2)
	}
}

// Drain stops acquiring new work while allowing active tasks to finish.
func (r *Runner) Drain() {
	if r.cancel != nil {
		r.cancel()
	}
}

// Stop waits for active tasks, cancelling them if the drain deadline expires.
func (r *Runner) Stop(ctx context.Context) {
	r.Drain()
	defer func() {
		if r.workCancel != nil {
			r.workCancel()
		}
	}()

	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("Runner stopped gracefully")
	case <-ctx.Done():
		slog.Warn("Runner drain timed out; cancelling active jobs")
		if r.workCancel != nil {
			r.workCancel()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}

	if ctx.Err() != nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := r.reclaim(cleanupCtx); err != nil {
		slog.Error("Failed to reclaim leases on shutdown", "error", err)
	}
}
