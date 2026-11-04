package gemini

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-platform/telemetry"
	"google.golang.org/genai"
)

func (providerClient *Provider) settleGeneration(ctx context.Context, id, modelName string, response *genai.GenerateContentResponse) (*provider.GenerateResponse, error) {
	result := &provider.GenerateResponse{
		InvocationID: id, Content: provider.NormalizeJSON(response.Text()), ModelName: response.ModelVersion,
	}
	if len(response.Candidates) > 0 {
		result.FinishReason = string(response.Candidates[0].FinishReason)
	}
	if result.ModelName == "" {
		result.ModelName = modelName
	}
	if response.UsageMetadata != nil {
		result.UsageKnown = true
		result.PromptTokens = int(response.UsageMetadata.PromptTokenCount)
		result.CandidateTokens = int(response.UsageMetadata.CandidatesTokenCount)
		result.CachedTokens = int(response.UsageMetadata.CachedContentTokenCount)
		result.ThinkingTokens = int(response.UsageMetadata.ThoughtsTokenCount)
		result.TotalTokens = int(response.UsageMetadata.TotalTokenCount)
	}
	// Use a bounded independent context: a successful upstream call must
	// settle even if its requesting HTTP client disconnected meanwhile.
	settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	settleErr := providerClient.ledger.Settle(settleCtx, id, "success", result)
	if settleErr != nil {
		telemetry.Event(settleCtx, "llm.accounting_failure")
	}
	settleCancel()
	if settleErr != nil {
		return nil, fmt.Errorf("persist upstream usage: %w", settleErr)
	}
	recordTokens(ctx, modelName, result)
	return result, nil
}
