// Package invocation defines the shared identity of a metered provider call.
package invocation

import "context"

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

type contextKey struct{}

// WithIdentity attributes provider work to its owner, durable job and billing snapshot.
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, identity)
}

// FromContext returns the invocation identity explicitly attached by the caller.
func FromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(contextKey{}).(Identity)
	return identity, ok
}
