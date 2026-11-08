package llm

import (
	"context"
	"fmt"

	"github.com/aleemkin/reka/internal/contracts/invocation"
)

func ApplyInvocation(ctx context.Context, req JSONRequest) JSONRequest {
	if identity, ok := invocation.FromContext(ctx); ok {
		if req.TariffVersion == "" {
			req.TariffVersion = identity.TariffVersion
		}
		if req.ClaimToken == "" {
			req.ClaimToken = identity.ClaimToken
		}
		if req.HoldID == "" && req.CallIndex <= 1 {
			req.HoldID = identity.HoldID
		}
		if req.Pool == "" {
			req.Pool = identity.Pool
		}
		if req.LogicalCallID == "" && identity.JobID != "" {
			step := req.CallIndex
			if step <= 0 {
				step = 1
			}
			req.LogicalCallID = fmt.Sprintf("%s:%s:%d", identity.JobID, req.Purpose, step)
		}
		if req.MaxOutputTokens <= 0 {
			req.MaxOutputTokens = 4096
		}
		if req.TenantID == "" {
			req.TenantID = identity.TenantID
		}
		if req.OperationID == "" {
			req.OperationID = identity.OperationID
		}
		if req.JobID == "" {
			req.JobID = identity.JobID
		}
	}
	return req
}
