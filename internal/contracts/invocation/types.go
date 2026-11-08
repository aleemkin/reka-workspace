// Package invocation defines the provider-neutral shape of one language model call.
package invocation

import "errors"

var ErrInvalidLimits = errors.New("invalid generation limits")

// Identity attributes a call to its owner, durable job and billing snapshot.
type Identity struct {
	TenantID      string `json:"tenant_id,omitempty"`
	OperationID   string `json:"operation_id,omitempty"`
	JobID         string `json:"job_id,omitempty"`
	Purpose       string `json:"purpose,omitempty"`
	TariffVersion string `json:"tariff_version,omitempty"`
	LogicalCallID string `json:"logical_call_id,omitempty"`
	ClaimToken    string `json:"claim_token,omitempty"`
	HoldID        string `json:"hold_id,omitempty"`
	Pool          string `json:"pool,omitempty"`
}

// GenerateRequest carries one structured JSON generation and its accounting identity.
type GenerateRequest struct {
	Identity
	Model             string  // Provider model identifier, chosen by task routing.
	SystemInstruction string  // Model behavior and instructions.
	Prompt            string  // Task input.
	Temperature       float32 // Sampling temperature.
	MaxTokens         int     // Maximum output tokens, including reasoning.
	InputFingerprint  string  // Canonical request digest; excludes credentials and claim tokens.
	CallGroup         string  // Stable group across resumed upstream attempts.
	CallAttempt       int64   // Monotonic dispatch index within the logical call.
}

// GenerateResponse is the generated content and provider-measured usage.
type GenerateResponse struct {
	FinishReason string `json:"finish_reason"`
	UsageKnown   bool   `json:"usage_known"`
	InvocationID string `json:"invocation_id"`
	Content      string `json:"content"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	Neurons      int64  `json:"neurons"`
	ModelName    string `json:"model_name"`
}
