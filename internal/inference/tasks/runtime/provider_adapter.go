package llm

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/inference/provider"
)

// Adapter lets the task repair loop call a provider.
type Adapter struct{ Provider provider.Provider }

// GenerateJSON runs one generation. A response cut short by the output limit
// is an error even if it parses, because its content is incomplete.
func (a Adapter) GenerateJSON(ctx context.Context, r JSONRequest) ([]byte, Usage, error) {
	r = ApplyInvocation(ctx, r)
	// Allow the 240-second upstream deadline to finish for every model task.
	// The enclosing task RPC bounds the complete repair loop.
	timeout := 250 * time.Second
	if r.Purpose == "extract_note" {
		timeout = 300 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	out, err := a.Provider.GenerateContent(ctx, provider.GenerateRequest{
		Identity: invocation.Identity{TenantID: r.TenantID, OperationID: r.OperationID, JobID: r.JobID, Purpose: r.Purpose, TariffVersion: r.TariffVersion, LogicalCallID: r.LogicalCallID, ClaimToken: r.ClaimToken, HoldID: r.HoldID, Pool: r.Pool},
		Model:    r.Model, SystemInstruction: r.System, Prompt: r.User, Temperature: float32(r.Temperature), MaxTokens: r.MaxOutputTokens,
	})
	if err != nil {
		return nil, Usage{}, err
	}
	if out.FinishReason != "" && out.FinishReason != "stop" {
		return nil, Usage{}, fmt.Errorf("incomplete generation: %s", out.FinishReason)
	}
	return []byte(out.Content), Usage{Model: out.ModelName, InvocationID: out.InvocationID, InputTokens: out.InputTokens, OutputTokens: out.OutputTokens, Neurons: out.Neurons, LatencyMs: time.Since(start).Milliseconds()}, nil
}
