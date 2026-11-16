package ai

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// A checkpointed call has a 15-minute deadline and a bounded commit/cleanup.
// Recovery waits longer and requires an explicit acknowledgement: a provider
// might have used the account's allowance despite losing its response.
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
	rows, err := s.DB.Reader().QueryContext(ctx, `SELECT id,model,created_at FROM ai_checkpoints WHERE user_id=$1 AND content IS NULL ORDER BY created_at,id LIMIT 100`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	requests := []PendingRequest{}
	for rows.Next() {
		var request PendingRequest
		if err := rows.Scan(&request.ID, &request.Model, &request.CreatedAt); err != nil {
			return nil, err
		}
		request.RecoverAfter = request.CreatedAt + requestRecoveryDelay.Milliseconds()
		requests = append(requests, request)
	}
	return requests, rows.Err()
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
		var created int64
		var completed bool
		err := tx.QueryRowContext(ctx, `SELECT created_at,content IS NOT NULL FROM ai_checkpoints WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, user).Scan(&created, &completed)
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
		if _, err = tx.ExecContext(ctx, `DELETE FROM ai_checkpoints WHERE id=$1 AND user_id=$2`, id, user); err != nil {
			return err
		}
		// Other unknown checkpoints still fence their own dispatches. Wake only
		// this user's paused jobs; successful checkpoints are never deleted.
		_, err = tx.ExecContext(ctx, `UPDATE jobs SET run_after=$1,blocked_reason='' WHERE tenant_id=$2 AND status='queued' AND blocked_reason='request_outcome_unknown'`, now, user)
		return err
	})
}
