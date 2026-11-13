// Package llm provides the generation port and invocation context for learning tasks.
package llm

import (
	"context"
)

// LLMProvider generates one JSON response for a task prompt.
type LLMProvider interface {
	GenerateJSON(ctx context.Context, req JSONRequest) (raw []byte, u Usage, err error)
}

// JSONRequest specifies one structured JSON generation.
type JSONRequest struct {
	TariffVersion   string
	LogicalCallID   string
	ClaimToken      string
	HoldID          string
	Pool            string
	CallIndex       int     // Repair step within the task, starting at 1.
	TenantID        string  // Owning account for usage accounting.
	OperationID     string  // Logical operation correlation.
	JobID           string  // Durable job correlation.
	Model           string  // Workers AI model identifier chosen by task routing.
	System          string  // System instruction.
	User            string  // Task input.
	Temperature     float64 // Sampling temperature.
	MaxOutputTokens int     // Output limit, including reasoning tokens.
	Purpose         string  // Task tag: extract_note, generate_questions or evaluate_attempt.
}

// Usage is the measured cost of one generation.
type Usage struct {
	SelectedModel string
	Reasoning     string
	PromptVersion string
	Model         string `json:"model"`
	InvocationID  string `json:"invocation_id,omitempty"`
	InputTokens   int    `json:"input_tokens"`
	OutputTokens  int    `json:"output_tokens"`
	Neurons       int64  `json:"neurons"`
	LatencyMs     int64  `json:"latency_ms"`
}
