package workersai

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/aleemkin/reka/internal/platform/telemetry"
	speechcontract "github.com/aleemkin/reka/internal/speech/quota"
)

var errNotSettled = errors.New("upstream outcome unknown")

func definite(err error) bool {
	var api *APIError
	if errors.As(err, &api) {
		return true
	}
	var transport *TransportError
	return errors.As(err, &transport) && !transport.Sent
}

func dispatch(ctx context.Context, accounts []string, task string, do func(ctx context.Context, account string) error) error {
	var excluded []string
	var retryAt time.Time
	for try := 0; try < len(accounts); try++ {
		account := accounts[try]
		if contains(excluded, account) {
			continue
		}
		upstreamCtx, finish := telemetry.Start(ctx, "workers_ai."+task)
		callErr := do(upstreamCtx, account)
		finish(callErr)
		if callErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !definite(callErr) {
			return errors.Join(errNotSettled, callErr)
		}
		reason, cooldown, moveOn := accountFailure(callErr)
		if !moveOn {
			return callErr
		}
		slog.WarnContext(ctx, "Workers AI account unavailable", "account", account, "reason", reason, "task", task)
		telemetry.Event(ctx, "workers_ai.account_failure")
		until := time.Now().Add(cooldown)
		if retryAt.IsZero() || until.Before(retryAt) {
			retryAt = until
		}
		excluded = append(excluded, account)
	}
	if retryAt.IsZero() {
		retryAt = time.Now().Add(time.Minute)
	}
	return &speechcontract.RetryError{At: retryAt}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
