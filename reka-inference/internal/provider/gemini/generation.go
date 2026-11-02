package gemini

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"time"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-platform/telemetry"
	"google.golang.org/genai"
)

const (
	maxRetries        = 4
	initialBackoff    = 500 * time.Millisecond
	maxBackoff        = 4 * time.Second
	rateLimitCooldown = 30 * time.Second
	authCooldown      = time.Hour
	transientCooldown = 5 * time.Second
)

// GenerateContent executes a generation request with retries and circuit breaking.
func (providerClient *Provider) GenerateContent(
	ctx context.Context,
	request provider.GenerateRequest,
) (*provider.GenerateResponse, error) {
	if request.MaxTokens <= 0 {
		request.MaxTokens = 2048
	}
	if request.MaxTokens > 65536 || request.Temperature < 0 || request.Temperature > 2 || math.IsNaN(float64(request.Temperature)) {
		return nil, provider.ErrInvalidLimits
	}
	if request.Model == "" {
		request.Model = providerClient.model
	}
	if request.TenantID == "" {
		return nil, provider.ErrIdentityRequired
	}
	if !providerClient.allowed[request.Model] {
		return nil, provider.ErrInvalidModel
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	providerClient.lifecycle.Lock()
	if providerClient.closed {
		providerClient.lifecycle.Unlock()
		return nil, errors.New("provider closed")
	}
	providerClient.active.Add(1)
	providerClient.lifecycle.Unlock()
	defer providerClient.active.Done()

	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-providerClient.stopCh:
			cancel()
		case <-callCtx.Done():
		}
	}()
	ctx = callCtx

	config := generationConfig(request)
	identifyRequest(&request)
	baseLogicalID := request.LogicalCallID
	if providerClient.ledger.commerce != nil && providerClient.ledger.commerce.Mode() == commerce.ModeEnforced && (!providerClient.ledger.commerce.HasCheckpoints() || baseLogicalID == "") {
		return nil, errors.New("paid generation requires logical call identity and encrypted checkpoints")
	}
	// Durable replay does not depend on provider availability, a cooling API key,
	// or an open circuit. Inspect every already-attempted call before admission.
	replayed, firstAttempt, err := providerClient.resumeGeneration(ctx, request, baseLogicalID)
	if err != nil || replayed != nil {
		return replayed, err
	}
	permit, err := providerClient.circuit.Allow()
	if err != nil {
		return nil, err
	}
	// Cancellation should release the permit, not count as a provider failure.
	finished := false
	defer func() {
		if !finished {
			permit.Release()
		}
	}()
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		providerClient.ledger.forgetWaiter(cleanup, providerClient.project, request)
	}()
	contents := genai.Text(request.Prompt)
	counted := false
	backoff := initialBackoff

	for attempt := firstAttempt; attempt <= firstAttempt+maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		slot, err := providerClient.pool.wait(ctx)
		if err != nil {
			return nil, err
		}
		id, err := invocationID()
		if err != nil {
			return nil, err
		}
		if baseLogicalID != "" && providerClient.ledger.commerce != nil && providerClient.ledger.commerce.HasCheckpoints() {
			request.LogicalCallID = fmt.Sprintf("%s/upstream/%d", baseLogicalID, attempt)
			request.CallGroup, request.CallAttempt = baseLogicalID, int64(attempt)
			digest := sha256.Sum256([]byte(request.TenantID + ":" + request.LogicalCallID))
			id = hex.EncodeToString(digest[:])
			previous, lookupErr := providerClient.ledger.commerce.LookupCall(ctx, request.TenantID, request.LogicalCallID, request.InputFingerprint)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if previous != nil {
				switch previous.State {
				case "success":
					var result provider.GenerateResponse
					if len(previous.Response) == 0 || json.Unmarshal(previous.Response, &result) != nil {
						return nil, commerce.ErrUnknownCall
					}
					permit.Success()
					finished = true
					return &result, nil
				case "failed":
					continue
				default:
					return nil, commerce.ErrUnknownCall
				}
			}
		}
		if !counted && providerClient.ledger.commerce != nil && providerClient.ledger.commerce.Mode() == commerce.ModeEnforced {
			countCtx, finishCount := telemetry.Start(ctx, "llm.count_tokens")
			count, countErr := slot.client.Models.CountTokens(countCtx, request.Model, contents, exactCountConfig(request, config))
			finishCount(countErr)
			if countErr != nil {
				return nil, fmt.Errorf("count paid request tokens: %w", countErr)
			}
			if count == nil || count.TotalTokens < 0 {
				return nil, provider.ErrInvalidLimits
			}
			request.ExactInputKnown = true
			request.ExactInputTokens = int(count.TotalTokens)
			counted = true
		}
		if err := providerClient.reserveGeneration(ctx, id, request, attempt); err != nil {
			return nil, err
		}

		upstreamCtx, finish := telemetry.Start(ctx, "llm.upstream")
		retry := &retryAdvice{}
		upstreamCtx = context.WithValue(upstreamCtx, retryAdviceKey{}, retry)
		response, callErr := slot.client.Models.GenerateContent(
			upstreamCtx,
			request.Model,
			contents,
			config,
		)

		finish(callErr)
		if callErr == nil {
			if response == nil {
				permit.Failure()
				finished = true
				if providerClient.ledger.commerce != nil && providerClient.ledger.commerce.HasCheckpoints() {
					return nil, commerce.ErrUnknownCall
				}
				return nil, fmt.Errorf("empty response from Gemini")
			}

			permit.Success()
			finished = true

			return providerClient.settleGeneration(ctx, id, request.Model, response)
		}

		// Cancellation is not evidence that the provider is unhealthy.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// A transport interruption can happen after upstream execution. Preserve
		// unknown instead of asserting failure without an HTTP response.
		var apiErr genai.APIError
		if errors.As(callErr, &apiErr) {
			slog.WarnContext(ctx, "Gemini upstream request failed", "status", apiErr.Code, "attempt", attempt, "model", request.Model)
			settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			settleErr := providerClient.ledger.Settle(settleCtx, id, "failed", nil)
			settleCancel()
			if settleErr != nil {
				telemetry.Event(ctx, "llm.accounting_failure")
				return nil, fmt.Errorf("persist upstream failure: %w", settleErr)
			}
		}

		if !errors.As(callErr, &apiErr) && providerClient.ledger.commerce != nil && providerClient.ledger.commerce.HasCheckpoints() {
			return nil, commerce.ErrUnknownCall
		}
		rateLimited := provider.IsRateLimitError(callErr)
		authFailed := provider.IsAuthError(callErr)
		transient := provider.IsTransientError(callErr)

		switch {
		case rateLimited:
			until := retryUntil(callErr, retry, time.Now())
			if err := providerClient.ledger.Cooldown(ctx, providerClient.project, request.Model, until); err != nil {
				telemetry.Event(ctx, "llm.accounting_failure")
				return nil, fmt.Errorf("persist provider cooldown: %w", err)
			}
			telemetry.Event(ctx, "llm.quota_exhausted")
			return nil, &QuotaError{At: until}
		case authFailed && providerClient.pool.count() > 1:
			slot.markCooldown(authCooldown)
		case transient && providerClient.pool.count() > 1:
			slot.markCooldown(transientCooldown)
		}

		// Retry transient errors, rate limits, and authentication errors
		// when another API key may work.
		retryable := transient ||
			rateLimited ||
			(authFailed && providerClient.pool.count() > 1)

		if !retryable || attempt == firstAttempt+maxRetries {
			permit.Failure()
			finished = true
			return nil, fmt.Errorf("gemini API error: %w", callErr)
		}

		// Exponential backoff with jitter.
		jitter := time.Duration(rand.Int64N(int64(backoff / 2)))
		timer := time.NewTimer(backoff + jitter)

		select {
		case <-timer.C:
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return nil, ctx.Err()
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}

	// The loop normally returns from success or failure.
	permit.Failure()
	finished = true
	return nil, fmt.Errorf("gemini request exhausted retries")
}
