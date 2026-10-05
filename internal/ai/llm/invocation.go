package llm

import (
	"context"
	"fmt"
)

func ApplyInvocation(ctx context.Context, req JSONRequest) JSONRequest {
	if identity, ok := FromContext(ctx); ok {
		if req.ClaimToken == "" {
			req.ClaimToken = identity.ClaimToken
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
