package llm

import (
	"context"

	"github.com/aleemkin/reka-contracts/invocation"
	"github.com/aleemkin/reka-contracts/learning"
)

type invocationKey struct{}
type invocationIdentity struct {
	tenantID, operationID, jobID            string
	tariffVersion, claimToken, holdID, pool string
}

// WithInvocation attributes learning tasks
// to the authenticated owner and durable operation.
func WithInvocation(ctx context.Context, tenantID, operationID, jobID string) context.Context {
	return context.WithValue(ctx, invocationKey{}, invocationIdentity{tenantID: tenantID, operationID: operationID, jobID: jobID})
}

// TaskIdentity returns the routing and accounting identity for a learning task.
// Inference assigns logical call IDs to individual generation and repair attempts.
func TaskIdentity(ctx context.Context, model, purpose string) invocation.Identity {
	v, _ := ctx.Value(invocationKey{}).(invocationIdentity)
	return invocation.Identity{Model: model, Purpose: purpose, TenantID: v.tenantID,
		OperationID: v.operationID, JobID: v.jobID, TariffVersion: v.tariffVersion,
		ClaimToken: v.claimToken, HoldID: v.holdID, Pool: v.pool}
}

func WithCommercialInvocation(ctx context.Context, tariff, claim, hold, pool string) context.Context {
	v, _ := ctx.Value(invocationKey{}).(invocationIdentity)
	v.tariffVersion, v.claimToken, v.holdID, v.pool = tariff, claim, hold, pool
	return context.WithValue(ctx, invocationKey{}, v)
}

type taskVersionKey struct{}

func WithTaskVersion(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, taskVersionKey{}, version)
}
func TaskVersion(ctx context.Context) string {
	if version, ok := ctx.Value(taskVersionKey{}).(string); ok && version != "" {
		return version
	}
	return learning.TaskVersion
}
