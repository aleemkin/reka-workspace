package invocation

import "errors"

var ErrInvalidLimits = errors.New("invalid generation limits")

// GenerateRequest contains the inputs and settings for generation.
type Identity struct {
	Model         string `json:"model,omitempty"`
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

// GenerateRequest carries routing and accounting identity through every upstream attempt.
type GenerateRequest struct {
	Identity
	SystemInstruction string  // Model behavior and instructions.
	Prompt            string  // Task or input text.
	JSONSchema        string  // Optional schema for structured JSON output.
	Temperature       float32 // Controls randomness.
	MaxTokens         int     // Maximum output tokens.
	ExactInputKnown   bool    // A zero token count is authoritative.
	ExactInputTokens  int     // CountTokens result, internal admission input.
	InputFingerprint  string  // Canonical request digest, excludes credentials and claim tokens.
	CallGroup         string  // Internal stable group across resumed upstream retries.
	CallAttempt       int64   // Monotonic dispatch index within the logical call.
}

// GenerateResponse contains the generated content and usage metadata.
type GenerateResponse struct {
	FinishReason    string // Provider completion reason, preserved in durable checkpoints.
	UsageKnown      bool   // Upstream provided token metadata (zero usage is meaningful).
	InvocationID    string
	CachedTokens    int
	ThinkingTokens  int
	TotalTokens     int
	Content         string // Generated text.
	PromptTokens    int    // Input tokens consumed.
	CandidateTokens int    // Output tokens generated.
	ModelName       string // Model that generated the response.
}
