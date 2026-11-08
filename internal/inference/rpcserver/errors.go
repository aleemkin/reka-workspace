package rpcserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/inference/workersai"
)

// learningError keeps provider bodies, prompts and credentials out of logs and
// RPC errors. Upstream availability failures defer durable jobs without using
// their retry budget; unknown outcomes keep checkpoint reconciliation.
func learningError(ctx context.Context, err error) error {
	var upstream *workersai.APIError
	switch {
	case errors.As(err, &upstream):
		slog.WarnContext(ctx, "learning provider failure", "provider_status", upstream.Status)
		if upstream.Status == http.StatusRequestTimeout || upstream.Status >= 500 {
			return commerce.EncodeError(&commerce.RetryError{At: time.Now().Add(time.Minute)})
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
