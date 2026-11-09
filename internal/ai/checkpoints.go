package ai

import (
	"context"
	"database/sql"
	"errors"
	"time"

	aidb "github.com/aleemkin/reka/internal/ai/postgres"
	"github.com/aleemkin/reka/internal/platform/jobs"
)

const backgroundRequestTimeout = 15 * time.Minute
const requestRecoveryDelay = backgroundRequestTimeout + 5*time.Minute

type PendingRequest struct {
	ID           string `json:"id"`
	Model        string `json:"model"`
	CreatedAt    int64  `json:"created_at"`
	RecoverAfter int64  `json:"recover_after"`
}

func (s *Service) PendingRequests(ctx context.Context) ([]PendingRequest, error) {
	user, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	checkpoints, err := aidb.PendingCheckpoints(ctx, s.DB.Reader(), user)
	if err != nil {
		return nil, err
	}
	requests := make([]PendingRequest, 0, len(checkpoints))
	for _, checkpoint := range checkpoints {
		requests = append(requests, PendingRequest{
			ID: checkpoint.ID, Model: checkpoint.Model, CreatedAt: checkpoint.CreatedAt,
			RecoverAfter: checkpoint.CreatedAt + requestRecoveryDelay.Milliseconds(),
		})
	}
	return requests, nil
}

func (s *Service) RecoverRequest(ctx context.Context, id string, acceptDuplicateUsage bool) error {
	user, err := userID(ctx)
	if err != nil {
		return err
	}
	if !acceptDuplicateUsage {
		return failure("duplicate_usage_acknowledgement_required", 400)
	}
	return s.DB.WriteTx(ctx, func(tx *sql.Tx) error {
		created, completed, err := aidb.LockCheckpoint(ctx, tx, id, user)
		if errors.Is(err, sql.ErrNoRows) {
			return failure("request_not_found", 404)
		}
		if err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		if completed || created+requestRecoveryDelay.Milliseconds() > now {
			return failure("request_not_recoverable", 409)
		}
		if err = aidb.DeleteCheckpoint(ctx, tx, id, user); err != nil {
			return err
		}
		return jobs.ResumeTenantTx(ctx, s.DB.Writer(), tx, user, "request_outcome_unknown")
	})
}
