// Package provider defines the language model port used by learning tasks.
package provider

import (
	"context"
	"errors"

	"github.com/aleemkin/reka/internal/contracts/invocation"
)

// Provider generates one structured JSON response per call.
type Provider interface {
	GenerateContent(context.Context, GenerateRequest) (*GenerateResponse, error)
}

// GenerateRequest carries one structured JSON generation and its accounting identity.
type GenerateRequest struct {
	invocation.Identity
	Model             string  // Provider model identifier, chosen by task routing.
	SystemInstruction string  // Model behavior and instructions.
	Prompt            string  // Task input.
	Temperature       float32 // Sampling temperature.
	MaxTokens         int     // Maximum output tokens, including reasoning.
	InputFingerprint  string  // Canonical request digest; excludes credentials and claim tokens.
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

// ErrIdentityRequired rejects calls that cannot be attributed to a tenant.
var ErrIdentityRequired = errors.New("tenant identity is required")

// ErrInvalidLimits rejects out-of-range generation settings.
var ErrInvalidLimits = errors.New("invalid generation limits")
