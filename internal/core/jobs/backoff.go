package jobs

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"math/big"
	"time"

	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// failJob handles an execution error by updating the job state in PostgreSQL.
//
// Retry Policy:
//  1. If runErr wraps NonRetryableError or attempts exceed max_attempts (8), the job
//     transitions directly to status 'dead' (dead-letter queue).
//  2. Otherwise, exponential backoff with full jitter is applied:
//     delay = min(1h, 5s * 2^attempts) + uniform_random(0, delay/4)
//     run_after is set to now + delay, and status transitions back to 'failed' (runnable after delay).
func (r *Runner) failJob(ctx context.Context, job *system.Job, runErr error) {
	telemetry.Event(ctx, "job.retry")
	attempts := job.Attempts
	isDead := IsNonRetryable(runErr)
	if isDead || job.Attempts >= job.MaxAttempts {
		telemetry.Event(ctx, "job.dead")
	}

	delay := time.Duration(1<<attempts) * baseBackoff
	if delay > maxBackoff || delay <= 0 {
		delay = maxBackoff
	}

	jitterMax := int64(delay / 4)
	if jitterMax > 0 {
		val, err := rand.Int(rand.Reader, big.NewInt(jitterMax))
		if err == nil {
			delay += time.Duration(val.Int64())
		}
	}

	now := time.Now().UnixMilli()
	retryRunAfter := now + delay.Milliseconds()

	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var blocked interface{ BillingBlocked() string }
	if errors.As(runErr, &blocked) {
		if err := r.queue.Repo.BlockForBilling(finalCtx, job.ID, job.ClaimToken, blocked.BillingBlocked(), now+30000, now); err != nil && !errors.Is(err, system.ErrLeaseLost) {
			slog.ErrorContext(ctx, "billing deferral failed", "job_id", job.ID)
		}
		return
	}
	var deferred interface{ RetryAt() time.Time }
	if errors.As(runErr, &deferred) {
		if err := r.queue.Repo.Defer(finalCtx, job.ID, job.ClaimToken, deferred.RetryAt().UnixMilli(), now); err != nil && !errors.Is(err, system.ErrLeaseLost) {
			slog.ErrorContext(ctx, "job quota deferral failed", "job_id", job.ID)
		}
		return
	}
	if err := r.queue.Repo.Fail(finalCtx, job.ID, job.ClaimToken, runErr.Error(), retryRunAfter, now, isDead); err != nil {
		slog.Error("Failed to update failed job", "job_id", job.ID, "error", err)
	}
}
