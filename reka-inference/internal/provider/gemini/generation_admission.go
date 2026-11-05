package gemini

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-platform/telemetry"
)

func (providerClient *Provider) reserveGeneration(ctx context.Context, id string, request provider.GenerateRequest, attempt int) error {
	for {
		wait, reserveErr := providerClient.ledger.Reserve(ctx, id, providerClient.project, request, attempt, time.Now())
		if reserveErr != nil {
			if errors.Is(reserveErr, commerce.ErrInputLimit) {
				return provider.ErrInvalidLimits
			}
			var quota *QuotaError
			if errors.As(reserveErr, &quota) {
				telemetry.Event(ctx, "llm.quota_exhausted")
			}
			return fmt.Errorf("reserve upstream invocation: %w", reserveErr)
		}
		if wait > 0 {
			telemetry.Event(ctx, "llm.quota_wait")
		}
		// Long shared cooldowns belong in the durable queue, not inside an
		// RPC that will expire and consume an ordinary failure attempt.
		if wait > 5*time.Second {
			return &QuotaError{At: time.Now().Add(wait)}
		}
		if wait <= 0 {
			break
		}
		timer := time.NewTimer(min(wait, time.Second))
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}

	return nil
}
