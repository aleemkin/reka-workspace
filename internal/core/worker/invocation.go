package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm"
	"github.com/aleemkin/reka/internal/core/store/system"
)

func (service *Service) invocation(ctx context.Context, vaultID, operationID string) (context.Context, error) {
	vault, err := service.vaultRepo.GetVault(ctx, vaultID)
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
		ctx = llm.WithTaskVersion(ctx, job.TaskVersion)
		identity.TariffVersion, identity.ClaimToken, identity.HoldID, identity.Pool = job.TariffVersion, job.ClaimToken, job.HoldID, pool
	}
	return invocation.WithIdentity(ctx, identity), nil
}

func (service *Service) domainCommitted(ctx context.Context) (bool, error) {
	if job := jobs.CurrentJob(ctx); job != nil {
		return system.NewJobRepo(service.noteRepo.DB()).DomainCommitted(ctx, job.ID)
	}
	return false, nil
}
func markDomainCommitted(ctx context.Context, repo *system.JobRepo) error {
	if job := jobs.CurrentJob(ctx); job != nil {
		return repo.MarkDomainCommitted(ctx, job.ID, job.ClaimToken, time.Now().UnixMilli())
	}
	return nil
}
