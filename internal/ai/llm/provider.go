package llm

import (
	"context"
)

type JSONGenerator interface {
	GenerateJSON(ctx context.Context, req JSONRequest) (raw []byte, u Usage, err error)
}

type JSONRequest struct {
	LogicalCallID string
	ClaimToken    string

	Pool            string
	CallIndex       int
	TenantID        string
	OperationID     string
	JobID           string
	Model           string
	System          string
	User            string
	Temperature     float64
	MaxOutputTokens int
	Purpose         string
}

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
