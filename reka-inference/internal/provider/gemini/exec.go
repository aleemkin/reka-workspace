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
	"strings"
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
func (g *Provider) GenerateContent(
	ctx context.Context,
	req provider.GenerateRequest,
) (*provider.GenerateResponse, error) {
	if req.MaxTokens <= 0 {
		req.MaxTokens = 2048
	}
	if req.MaxTokens > 65536 || req.Temperature < 0 || req.Temperature > 2 || math.IsNaN(float64(req.Temperature)) {
		return nil, provider.ErrInvalidLimits
	}
	if req.Model == "" {
		req.Model = g.model
	}
	if req.TenantID == "" {
		return nil, provider.ErrIdentityRequired
	}
	if !g.allowed[req.Model] {
		return nil, provider.ErrInvalidModel
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g.lifecycle.Lock()
	if g.closed {
		g.lifecycle.Unlock()
		return nil, errors.New("provider closed")
	}
	g.active.Add(1)
	g.lifecycle.Unlock()
	defer g.active.Done()

	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-g.stopCh:
			cancel()
		case <-callCtx.Done():
		}
	}()
	ctx = callCtx

	cfg := &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
		HTTPOptions:      &genai.HTTPOptions{RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr(int32(1))}},
	}

	if req.SystemInstruction != "" {
		cfg.SystemInstruction = &genai.Content{
			Parts: []*genai.Part{
				{Text: req.SystemInstruction},
			},
		}
	}

	cfg.Temperature = &req.Temperature

	if req.MaxTokens > 0 {
		cfg.MaxOutputTokens = int32(req.MaxTokens)
	}

	fingerprintBytes, _ := json.Marshal(struct {
		Model, System, Prompt, Schema, Tariff string
		Temperature                           float32
		MaxTokens                             int
	}{req.Model, req.SystemInstruction, req.Prompt, req.JSONSchema, req.TariffVersion, req.Temperature, req.MaxTokens})
	fingerprint := sha256.Sum256(fingerprintBytes)
	req.InputFingerprint = hex.EncodeToString(fingerprint[:])
	if req.LogicalCallID == "" && req.JobID != "" {
		req.LogicalCallID = req.JobID + "/" + req.Purpose
	}
	baseLogicalID := req.LogicalCallID
	if g.ledger.commerce != nil && g.ledger.commerce.Mode() == commerce.ModeEnforced && (!g.ledger.commerce.HasCheckpoints() || baseLogicalID == "") {
		return nil, errors.New("paid generation requires logical call identity and encrypted checkpoints")
	}
	// Durable replay does not depend on provider availability, a cooling API key,
	// or an open circuit. Inspect every already-attempted call before admission.
	firstAttempt := 0
	if baseLogicalID != "" && g.ledger.commerce != nil && g.ledger.commerce.HasCheckpoints() {
		latest, err := g.ledger.commerce.LatestCall(ctx, req.TenantID, baseLogicalID, req.InputFingerprint)
		if err != nil {
			return nil, err
		}
		if latest != nil {
			switch latest.State {
			case "success":
				var result provider.GenerateResponse
				if len(latest.Response) == 0 || json.Unmarshal(latest.Response, &result) != nil {
					return nil, commerce.ErrUnknownCall
				}
				return &result, nil
			case "failed":
				if latest.Attempt > math.MaxInt32-maxRetries-1 {
					return nil, provider.ErrInvalidLimits
				}
				firstAttempt = int(latest.Attempt) + 1
			default:
				return nil, commerce.ErrUnknownCall
			}
		}
		// Preserve replay protection for checkpoints written before call groups
		// were introduced. Newly written groups use the indexed lookup above.
		for ; latest == nil && firstAttempt <= maxRetries; firstAttempt++ {
			logical := fmt.Sprintf("%s/upstream/%d", baseLogicalID, firstAttempt)
			previous, err := g.ledger.commerce.LookupCall(ctx, req.TenantID, logical, req.InputFingerprint)
			if err != nil {
				return nil, err
			}
			if previous == nil {
				break
			}
			switch previous.State {
			case "success":
				var result provider.GenerateResponse
				if len(previous.Response) == 0 || json.Unmarshal(previous.Response, &result) != nil {
					return nil, commerce.ErrUnknownCall
				}
				return &result, nil
			case "failed":
			default:
				return nil, commerce.ErrUnknownCall
			}
		}
	}
	permit, err := g.circuit.Allow()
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
		g.ledger.forgetWaiter(cleanup, g.project, req)
	}()
	contents := genai.Text(req.Prompt)
	counted := false
	backoff := initialBackoff

	for attempt := firstAttempt; attempt <= firstAttempt+maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		slot, err := g.pool.wait(ctx)
		if err != nil {
			return nil, err
		}
		id, err := invocationID()
		if err != nil {
			return nil, err
		}
		if baseLogicalID != "" && g.ledger.commerce != nil && g.ledger.commerce.HasCheckpoints() {
			req.LogicalCallID = fmt.Sprintf("%s/upstream/%d", baseLogicalID, attempt)
			req.CallGroup, req.CallAttempt = baseLogicalID, int64(attempt)
			digest := sha256.Sum256([]byte(req.TenantID + ":" + req.LogicalCallID))
			id = hex.EncodeToString(digest[:])
			previous, lookupErr := g.ledger.commerce.LookupCall(ctx, req.TenantID, req.LogicalCallID, req.InputFingerprint)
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
		if !counted && g.ledger.commerce != nil && g.ledger.commerce.Mode() == commerce.ModeEnforced {
			countCtx, finishCount := telemetry.Start(ctx, "llm.count_tokens")
			count, countErr := slot.client.Models.CountTokens(countCtx, req.Model, contents, exactCountConfig(req, cfg))
			finishCount(countErr)
			if countErr != nil {
				return nil, fmt.Errorf("count paid request tokens: %w", countErr)
			}
			if count == nil || count.TotalTokens < 0 {
				return nil, provider.ErrInvalidLimits
			}
			req.ExactInputKnown = true
			req.ExactInputTokens = int(count.TotalTokens)
			counted = true
		}
		for {
			wait, reserveErr := g.ledger.Reserve(ctx, id, g.project, req, attempt, time.Now())
			if reserveErr != nil {
				if errors.Is(reserveErr, commerce.ErrInputLimit) {
					return nil, provider.ErrInvalidLimits
				}
				var quota *QuotaError
				if errors.As(reserveErr, &quota) {
					telemetry.Event(ctx, "llm.quota_exhausted")
				}
				return nil, fmt.Errorf("reserve upstream invocation: %w", reserveErr)
			}
			if wait > 0 {
				telemetry.Event(ctx, "llm.quota_wait")
			}
			if wait <= 0 {
				break
			}
			timer := time.NewTimer(min(wait, time.Second))
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			}
		}

		upstreamCtx, finish := telemetry.Start(ctx, "llm.upstream")
		retry := &retryAdvice{}
		upstreamCtx = context.WithValue(upstreamCtx, retryAdviceKey{}, retry)
		resp, callErr := slot.client.Models.GenerateContent(
			upstreamCtx,
			req.Model,
			contents,
			cfg,
		)

		finish(callErr)
		if callErr == nil {
			if resp == nil {
				permit.Failure()
				finished = true
				if g.ledger.commerce != nil && g.ledger.commerce.HasCheckpoints() {
					return nil, commerce.ErrUnknownCall
				}
				return nil, fmt.Errorf("empty response from Gemini")
			}

			permit.Success()
			finished = true

			result := &provider.GenerateResponse{
				InvocationID: id, Content: provider.NormalizeJSON(resp.Text()), ModelName: resp.ModelVersion,
			}
			if result.ModelName == "" {
				result.ModelName = req.Model
			}
			if resp.UsageMetadata != nil {
				result.UsageKnown = true
				result.PromptTokens = int(resp.UsageMetadata.PromptTokenCount)
				result.CandidateTokens = int(resp.UsageMetadata.CandidatesTokenCount)
				result.CachedTokens = int(resp.UsageMetadata.CachedContentTokenCount)
				result.ThinkingTokens = int(resp.UsageMetadata.ThoughtsTokenCount)
				result.TotalTokens = int(resp.UsageMetadata.TotalTokenCount)
			}
			// Use a bounded independent context: a successful upstream call must
			// settle even if its requesting HTTP client disconnected meanwhile.
			settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			settleErr := g.ledger.Settle(settleCtx, id, "success", result)
			if settleErr != nil {
				telemetry.Event(settleCtx, "llm.accounting_failure")
			}
			settleCancel()
			if settleErr != nil {
				return nil, fmt.Errorf("persist upstream usage: %w", settleErr)
			}
			recordTokens(ctx, req.Model, result)
			return result, nil
		}

		// Cancellation is not evidence that the provider is unhealthy.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// A transport interruption can happen after upstream execution. Preserve
		// unknown instead of asserting failure without an HTTP response.
		var apiErr genai.APIError
		if errors.As(callErr, &apiErr) {
			slog.WarnContext(ctx, "Gemini upstream request failed", "status", apiErr.Code, "attempt", attempt, "model", req.Model)
			settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			settleErr := g.ledger.Settle(settleCtx, id, "failed", nil)
			settleCancel()
			if settleErr != nil {
				telemetry.Event(ctx, "llm.accounting_failure")
				return nil, fmt.Errorf("persist upstream failure: %w", settleErr)
			}
		}

		if !errors.As(callErr, &apiErr) && g.ledger.commerce != nil && g.ledger.commerce.HasCheckpoints() {
			return nil, commerce.ErrUnknownCall
		}
		rateLimited := provider.IsRateLimitError(callErr)
		authFailed := provider.IsAuthError(callErr)
		transient := provider.IsTransientError(callErr)

		switch {
		case rateLimited:
			until := retryUntil(callErr, retry, time.Now())
			if err := g.ledger.Cooldown(ctx, g.project, req.Model, until); err != nil {
				telemetry.Event(ctx, "llm.accounting_failure")
				return nil, fmt.Errorf("persist provider cooldown: %w", err)
			}
			telemetry.Event(ctx, "llm.quota_exhausted")
			return nil, &QuotaError{At: until}
		case authFailed && g.pool.count() > 1:
			slot.markCooldown(authCooldown)
		case transient && g.pool.count() > 1:
			slot.markCooldown(transientCooldown)
		}

		// Retry transient errors, rate limits, and authentication errors
		// when another API key may work.
		retryable := transient ||
			rateLimited ||
			(authFailed && g.pool.count() > 1)

		if !retryable || attempt == firstAttempt+maxRetries {
			permit.Failure()
			finished = true
			return nil, fmt.Errorf("Gemini API error: %w", callErr)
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
	return nil, fmt.Errorf("Gemini request exhausted retries")
}

// The pinned SDK rejects CountTokensConfig.SystemInstruction on the Developer
// API. Its supported body hook sends the API's complete generateContentRequest
// envelope instead, including precisely the steering and limits used to generate.
// https://ai.google.dev/api/tokens#request-body
func exactCountConfig(req provider.GenerateRequest, cfg *genai.GenerateContentConfig) *genai.CountTokensConfig {
	options := *cfg.HTTPOptions
	options.ExtrasRequestProvider = func(body map[string]any) map[string]any {
		generation := map[string]any{
			"model":    "models/" + strings.TrimPrefix(req.Model, "models/"),
			"contents": body["contents"],
			"generationConfig": map[string]any{
				"responseMimeType": cfg.ResponseMIMEType,
				"temperature":      req.Temperature,
				"maxOutputTokens":  req.MaxTokens,
			},
		}
		if cfg.SystemInstruction != nil {
			generation["systemInstruction"] = cfg.SystemInstruction
		}
		return map[string]any{"generateContentRequest": generation}
	}
	return &genai.CountTokensConfig{HTTPOptions: &options}
}
