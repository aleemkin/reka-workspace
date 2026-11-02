package gemini

import (
	"context"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-platform/telemetry"
	"math"
)

func recordTokens(ctx context.Context, configuredModel string, response *provider.GenerateResponse) {
	if !validResponseUsage(response) {
		return
	}
	telemetry.Tokens(ctx, configuredModel, response.PromptTokens, response.CandidateTokens, response.ThinkingTokens, response.CachedTokens)
}

func validResponseUsage(response *provider.GenerateResponse) bool {
	if response == nil || !response.UsageKnown {
		return false
	}
	i, c, o, t, total := response.PromptTokens, response.CachedTokens, response.CandidateTokens, response.ThinkingTokens, response.TotalTokens
	if i < 0 || c < 0 || c > i || o < 0 || t < 0 || total < 0 || o > math.MaxInt-t || i > math.MaxInt-o-t {
		return false
	}
	return total == i+o+t
}
