package llm

import (
	"context"
	"fmt"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
)

func WithTaskContext(ctx context.Context, vaults *knowledge.VaultRepo, vaultID, operationID string) (context.Context, error) {
	vault, err := vaults.GetVault(ctx, vaultID)
	if err != nil {
		return ctx, err
	}
	if vault == nil || vault.UserID == "" {
		return ctx, fmt.Errorf("vault not found")
	}
	identity := invocation.Identity{TenantID: vault.UserID, OperationID: operationID}
	if job := jobs.CurrentJob(ctx); job != nil {
		identity.JobID = job.ID
		pool := "background"
		if job.Priority == 0 {
			pool = "interactive"
		}
		ctx = WithTaskVersion(ctx, job.TaskVersion)
		identity.TariffVersion, identity.ClaimToken, identity.HoldID, identity.Pool = job.TariffVersion, job.ClaimToken, job.HoldID, pool
	}
	return invocation.WithIdentity(ctx, identity), nil
}
