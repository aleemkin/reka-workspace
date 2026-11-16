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
//  1. If runErr wraps NonRetryableError, the job becomes 'dead'.
//  2. If its attempts are used up, it is revived after the next UTC midnight
//     while it has revivals left (see budgetFor), and otherwise becomes 'dead'.
//  3. Otherwise, exponential backoff with full jitter is applied:
//     delay = min(1h, 5s * 2^attempts) + uniform_random(0, delay/4)
//     run_after is set to now + delay, and status transitions back to 'failed' (runnable after delay).
func (r *Runner) failJob(ctx context.Context, job *system.Job, runErr error) {
	telemetry.Event(ctx, "job.retry")
	attempts := job.Attempts
	isDead := IsNonRetryable(runErr)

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
		var paused interface{ PauseReason() string }
		if errors.As(runErr, &paused) {
			if err := r.queue.Repo.BlockForBilling(finalCtx, job.ID, job.ClaimToken, paused.PauseReason(), deferred.RetryAt().UnixMilli(), now); err != nil && !errors.Is(err, system.ErrLeaseLost) {
				slog.ErrorContext(ctx, "AI deferral failed", "job_id", job.ID)
			}
			return
		}
		if err := r.queue.Repo.Defer(finalCtx, job.ID, job.ClaimToken, deferred.RetryAt().UnixMilli(), now); err != nil && !errors.Is(err, system.ErrLeaseLost) {
			slog.ErrorContext(ctx, "job quota deferral failed", "job_id", job.ID)
		}
		return
	}
	status, err := r.queue.Repo.Fail(finalCtx, job.ID, job.ClaimToken, runErr.Error(), retryRunAfter, NextRevival(time.Now()), now, isDead)
	if err != nil {
		if !errors.Is(err, system.ErrLeaseLost) {
			slog.Error("Failed to update failed job", "job_id", job.ID, "error", err)
		}
		return
	}
	if status == "dead" {
		telemetry.Event(ctx, "job.dead")
		r.died(finalCtx, job)
	}
}

// NextRevival is when an exhausted job gets its fresh budget: shortly after the
// next 00:00 UTC, when Workers AI daily quotas reset. Up to 15 minutes of
// jitter spreads revived jobs out.
func NextRevival(now time.Time) int64 {
	midnight := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	jitter := time.Duration(0)
	if n, err := rand.Int(rand.Reader, big.NewInt(int64(15*time.Minute))); err == nil {
		jitter = time.Duration(n.Int64())
	}
	return midnight.Add(jitter).UnixMilli()
}
