package llm

import "context"

type Identity struct {
	TenantID    string `json:"tenant_id,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
	JobID       string `json:"job_id,omitempty"`
	Purpose     string `json:"purpose,omitempty"`

	LogicalCallID string `json:"logical_call_id,omitempty"`
	ClaimToken    string `json:"claim_token,omitempty"`

	Pool string `json:"pool,omitempty"`
}

type contextKey struct{}

func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, identity)
}

func FromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(contextKey{}).(Identity)
	return identity, ok
}
