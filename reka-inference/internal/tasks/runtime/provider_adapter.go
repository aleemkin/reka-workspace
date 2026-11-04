package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aleemkin/reka-inference/internal/provider"
)

// Adapter lets the task repair loop use the provider without sharing Core code.
type Adapter struct{ Provider provider.Provider }

func (a Adapter) GenerateJSON(ctx context.Context, r JSONRequest) ([]byte, Usage, error) {
	r = ApplyInvocation(ctx, r)
	timeout := 110 * time.Second
	if r.Purpose == "extract_note" {
		timeout = 300 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	var schema string
	if r.Schema != nil {
		raw, err := json.Marshal(r.Schema)
		if err != nil {
			return nil, Usage{}, err
		}
		schema = string(raw)
	}
	out, err := a.Provider.GenerateContent(ctx, provider.GenerateRequest{Identity: provider.Identity{Model: r.Model, TenantID: r.TenantID, OperationID: r.OperationID, JobID: r.JobID, Purpose: r.Purpose, TariffVersion: r.TariffVersion, LogicalCallID: r.LogicalCallID, ClaimToken: r.ClaimToken, HoldID: r.HoldID, Pool: r.Pool}, JSONSchema: schema, SystemInstruction: r.System, Prompt: r.User, Temperature: float32(r.Temperature), MaxTokens: r.MaxOutputTokens})
	if err != nil {
		return nil, Usage{}, err
	}
	if out.FinishReason != "" && out.FinishReason != "STOP" {
		return nil, Usage{}, fmt.Errorf("incomplete generation: %s", out.FinishReason)
	}
	return []byte(out.Content), Usage{Model: out.ModelName, InvocationID: out.InvocationID, InputTokens: out.PromptTokens, OutputTokens: out.CandidateTokens, CachedTokens: out.CachedTokens, ThinkingTokens: out.ThinkingTokens, TotalTokens: out.TotalTokens, LatencyMs: time.Since(start).Milliseconds()}, nil
}
