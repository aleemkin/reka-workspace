package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aleemkin/reka/internal/ai/llm"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

func (s *Store) TaskContext(ctx context.Context, vaultID, operationID string) (context.Context, error) {
	vault, err := s.Vaults().GetVault(ctx, vaultID)
	if err != nil {
		return ctx, err
	}
	if vault == nil || vault.UserID == "" {
		return ctx, fmt.Errorf("vault not found")
	}
	identity := llm.Identity{TenantID: vault.UserID, OperationID: operationID}
	if job := jobs.CurrentJob(ctx); job != nil {
		identity.JobID = job.ID
		ctx = llm.WithTaskVersion(ctx, job.TaskVersion)
		identity.ClaimToken, identity.Pool = job.ClaimToken, job.Pool
	}
	return llm.WithIdentity(ctx, identity), nil
}

func (s *Store) ReportExtractionProgress(ctx context.Context, stage string, completed, total int) {
	invocation, _ := llm.FromContext(ctx)
	revision, ok := strings.CutPrefix(invocation.OperationID, "extract:")
	if !ok {
		return
	}
	progress, _ := json.Marshal(map[string]any{"stage": stage, "completed": completed, "total": total})
	_ = s.Notes().SaveExtractionProgress(ctx, revision, invocation.TenantID, string(progress))
}
