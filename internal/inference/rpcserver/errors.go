package rpcserver

import (
	"context"
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"log/slog"
	"net/http"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/inference/workersai"
)

// learningError keeps provider bodies, prompts and credentials out of logs and
// RPC errors. A model timeout or server error was a paid call, so it is an
// ordinary failure that uses the job's retry budget. Only missing capacity
// (no account available) defers a job for free.
func learningError(ctx context.Context, err error) error {
	var upstream *workersai.APIError
	switch {
	case errors.As(err, &upstream):
		slog.WarnContext(ctx, "learning provider failure", "provider_status", upstream.Status)
		if upstream.Status == http.StatusRequestTimeout {
			return status.Error(codes.Unavailable, "language model timed out")
		}
		if upstream.Status >= 500 {
			return status.Error(codes.Unavailable, "language model failed")
		}
	default:
		slog.WarnContext(ctx, "learning task failed", "error_type", errorType(err))
	}
	return commerce.EncodeError(err)
}

func errorType(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	}
	return "task_or_service"
}
