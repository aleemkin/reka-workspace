package llm

import (
	"context"
	"fmt"
)

type invocationKey struct{}
type invocationIdentity struct {
	tenantID, operationID, jobID            string
	tariffVersion, claimToken, holdID, pool string
}

// WithInvocation attributes all provider requests, including task repair calls,
// to the authenticated owner and durable operation.
func WithInvocation(ctx context.Context, tenantID, operationID, jobID string) context.Context {
	return context.WithValue(ctx, invocationKey{}, invocationIdentity{tenantID: tenantID, operationID: operationID, jobID: jobID})
}

func ApplyInvocation(ctx context.Context, req JSONRequest) JSONRequest {
	if identity, ok := ctx.Value(invocationKey{}).(invocationIdentity); ok {
		if req.TariffVersion == "" {
			req.TariffVersion = identity.tariffVersion
		}
		if req.ClaimToken == "" {
			req.ClaimToken = identity.claimToken
		}
		if req.HoldID == "" && req.CallIndex <= 1 {
			req.HoldID = identity.holdID
		}
		if req.Pool == "" {
			req.Pool = identity.pool
		}
		if req.LogicalCallID == "" && identity.jobID != "" {
			step := req.CallIndex
			if step <= 0 {
				step = 1
			}
			req.LogicalCallID = fmt.Sprintf("%s:%s:%d", identity.jobID, req.Purpose, step)
		}
		if req.MaxOutputTokens <= 0 {
			req.MaxOutputTokens = 4096
		}
		if req.TenantID == "" {
			req.TenantID = identity.tenantID
		}
		if req.OperationID == "" {
			req.OperationID = identity.operationID
		}
		if req.JobID == "" {
			req.JobID = identity.jobID
		}
	}
	return req
}

func WithCommercialInvocation(ctx context.Context, tariff, claim, hold, pool string) context.Context {
	v, _ := ctx.Value(invocationKey{}).(invocationIdentity)
	v.tariffVersion, v.claimToken, v.holdID, v.pool = tariff, claim, hold, pool
	return context.WithValue(ctx, invocationKey{}, v)
}
