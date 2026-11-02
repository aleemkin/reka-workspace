package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
)

func (service *Service) modelFor(ctx context.Context) string {
	if job := jobs.CurrentJob(ctx); job != nil && job.Model != "" {
		return job.Model
	}
	return service.modelFast
}
func (service *Service) invocation(ctx context.Context, vaultID, operationID string) (context.Context, error) {
	repository := service.vaultRepo
	if repository == nil {
		repository = knowledge.NewVaultRepo(service.evalRepo.DB())
	}
	vault, err := repository.GetVault(ctx, vaultID)
	if err != nil {
		return ctx, err
	}
	if vault == nil || vault.UserID == "" {
		return ctx, fmt.Errorf("vault not found")
	}
	jobID := ""
	if job := jobs.CurrentJob(ctx); job != nil {
		jobID = job.ID
	}
	ctx = llm.WithInvocation(ctx, vault.UserID, operationID, jobID)
	if job := jobs.CurrentJob(ctx); job != nil {
		pool := "background"
		if job.Priority == 0 {
			pool = "interactive"
		}
		ctx = llm.WithTaskVersion(ctx, job.TaskVersion)
		ctx = llm.WithCommercialInvocation(ctx, job.TariffVersion, job.ClaimToken, job.HoldID, pool)
	}
	return ctx, nil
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
