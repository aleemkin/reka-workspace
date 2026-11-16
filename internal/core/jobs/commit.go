package jobs

import (
	"context"
	"time"

	"github.com/aleemkin/reka/internal/core/store/system"
)

func DomainCommitted(ctx context.Context, repo *system.JobRepo) (bool, error) {
	if job := CurrentJob(ctx); job != nil {
		return repo.DomainCommitted(ctx, job.ID)
	}
	return false, nil
}
func MarkDomainCommitted(ctx context.Context, repo *system.JobRepo) error {
	if job := CurrentJob(ctx); job != nil {
		return repo.MarkDomainCommitted(ctx, job.ID, job.ClaimToken, time.Now().UnixMilli())
	}
	return nil
}
