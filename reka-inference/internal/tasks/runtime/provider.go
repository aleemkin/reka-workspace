// Package llm provides the generation port and invocation context for learning tasks.
package llm

import (
	"context"
)

// LLMProvider generates structured JSON outputs from Large Language Models.
// Implementations enforce schema conformity, token counting, and backoff retries.
type LLMProvider interface {
	// GenerateJSON sends a prompt request to the LLM and returns the verified JSON response, token usage, or error.
	GenerateJSON(ctx context.Context, req JSONRequest) (raw []byte, u Usage, err error)
}

// JSONRequest specifies parameters for a structured JSON generation task.
type JSONRequest struct {
	TariffVersion   string
	LogicalCallID   string
	ClaimToken      string
	HoldID          string
	Pool            string
	CallIndex       int
	TenantID        string  // Owning account for persistent upstream accounting
	OperationID     string  // Logical operation correlation
	JobID           string  // Durable job correlation
	Model           string  // Provider-specific model identifier (e.g. "gemini-flash-lite-latest")
	System          string  // System instruction establishing persona and behavioral boundaries
	User            string  // User prompt containing task input data
	Schema          any     // Optional JSON Schema object enforcing output structure
	Temperature     float64 // Sampling temperature (0.0 for deterministic evaluation, 0.1-0.3 for extraction)
	MaxOutputTokens int     // Maximum output generation token limit
	Purpose         string  // Diagnostic purpose tag: "extract_note", "generate_questions", "evaluate_attempt"
}

// Usage captures token consumption and round-trip latency for billing and rate control.
type Usage struct {
	Model          string `json:"model"`
	InvocationID   string `json:"invocation_id,omitempty"`
	CachedTokens   int    `json:"cached_tokens"`
	ThinkingTokens int    `json:"thinking_tokens"`
	TotalTokens    int    `json:"total_tokens"`
	InputTokens    int    `json:"input_tokens"`  // Total prompt/context tokens consumed
	OutputTokens   int    `json:"output_tokens"` // Total generated response tokens consumed
	LatencyMs      int64  `json:"latency_ms"`    // Wall-clock request latency in milliseconds
}
