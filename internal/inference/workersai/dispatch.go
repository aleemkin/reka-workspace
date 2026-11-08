package workersai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// Admission is the Commerce surface used to admit, settle and replay calls.
type Admission interface {
	WorkersAIReserve(context.Context, commerce.WorkersAIReservation) (string, error)
	WorkersAISettle(ctx context.Context, id, outcome string, usage commerce.UsageReport) error
	WorkersAIReportFailure(ctx context.Context, account, reason string, until time.Time) error
	LookupCall(ctx context.Context, tenant, logicalID, fingerprint string) (*commerce.Call, error)
	LatestCall(ctx context.Context, tenant, group, fingerprint string) (*commerce.Call, error)
	HasCheckpoints() bool
	Mode() string
}

// attempt is one admitted upstream call on one account.
type attempt struct {
	reservation commerce.WorkersAIReservation
	account     string
}

// errNotSettled marks an attempt whose upstream outcome is unknown.
var errNotSettled = errors.New("upstream outcome unknown")

// run admits r on the least-used eligible account and calls do. Failures that
// belong to the account (authentication, rate limits, capacity, server errors,
// unreachable endpoint) put that account into cooldown and move the call to
// another account. Each try uses the reservation produced by next, so every
// upstream dispatch has its own durable record.
func run(ctx context.Context, admission Admission, accounts int, next func(try int) (commerce.WorkersAIReservation, error), do func(context.Context, attempt) (commerce.UsageReport, error)) (commerce.UsageReport, error) {
	var excluded []string
	for try := 0; try < accounts; try++ {
		r, err := next(try)
		if err != nil {
			return commerce.UsageReport{}, err
		}
		r.ExcludeAccounts = excluded
		account, err := admission.WorkersAIReserve(ctx, r)
		if err != nil {
			return commerce.UsageReport{}, err
		}
		upstreamCtx, finish := telemetry.Start(ctx, "workers_ai."+r.Task)
		usage, callErr := do(upstreamCtx, attempt{reservation: r, account: account})
		finish(callErr)
		if callErr == nil {
			telemetry.Neurons(ctx, r.Task, r.Model, usage.Neurons)
			return usage, settle(ctx, admission, r.ID, "success", usage)
		}
		if ctx.Err() != nil {
			return commerce.UsageReport{}, ctx.Err()
		}
		if errors.Is(callErr, errNotSettled) || !definite(callErr) {
			// The provider may have executed the request; keep the reservation.
			return commerce.UsageReport{}, errors.Join(errNotSettled, callErr)
		}
		if err := settle(ctx, admission, r.ID, "failed", commerce.UsageReport{}); err != nil {
			return commerce.UsageReport{}, err
		}
		reason, cooldown, moveOn := accountFailure(callErr)
		if !moveOn {
			return commerce.UsageReport{}, callErr
		}
		slog.WarnContext(ctx, "Workers AI account unavailable", "account", account, "reason", reason, "task", r.Task)
		telemetry.Event(ctx, "workers_ai.account_failure")
		report, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = admission.WorkersAIReportFailure(report, account, reason, time.Now().Add(cooldown))
		cancel()
		if err != nil {
			return commerce.UsageReport{}, fmt.Errorf("record Workers AI account failure: %w", err)
		}
		excluded = append(excluded, account)
	}
	return commerce.UsageReport{}, &commerce.RetryError{At: time.Now().Add(time.Minute)}
}

// definite reports whether the provider certainly did not complete the call.
func definite(err error) bool {
	var api *APIError
	if errors.As(err, &api) {
		return true
	}
	var transport *TransportError
	return errors.As(err, &transport) && !transport.Sent
}

// settle uses an independent bounded context: a call that ran upstream must be
// recorded even if the requesting client has gone away.
func settle(ctx context.Context, admission Admission, id, outcome string, usage commerce.UsageReport) error {
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := admission.WorkersAISettle(settleCtx, id, outcome, usage); err != nil {
		telemetry.Event(ctx, "workers_ai.accounting_failure")
		return fmt.Errorf("record Workers AI usage: %w", err)
	}
	return nil
}

// wholeNeurons rounds reported usage up so a call is never recorded as free.
func wholeNeurons(n float64) int64 {
	if n <= 0 || math.IsNaN(n) {
		return 0
	}
	if n > math.MaxInt64/2 {
		return math.MaxInt64 / 2
	}
	return int64(math.Ceil(n))
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
