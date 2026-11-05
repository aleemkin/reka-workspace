package rpcserver

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider/resilience"
	"google.golang.org/genai"
)

// Keep provider bodies, prompts and credentials out of logs and RPC errors.
// Confirmed upstream availability failures defer durable jobs without exhausting
// their retry budget. Unknown transport outcomes retain checkpoint reconciliation.
func learningError(ctx context.Context, err error) error {
	var upstream genai.APIError
	if errors.As(err, &upstream) {
		slog.WarnContext(ctx, "learning provider failure", "provider_status", upstream.Code)
		switch upstream.Code {
		case 500, 502, 503, 504:
			return commerce.EncodeError(&commerce.RetryError{At: time.Now().Add(time.Minute)})
		}
	} else if errors.Is(err, resilience.ErrCircuitOpen) {
		slog.WarnContext(ctx, "learning provider circuit open")
		return commerce.EncodeError(&commerce.RetryError{At: time.Now().Add(time.Minute)})
	} else {
		slog.WarnContext(ctx, "learning task failed", "error_type", errorType(err))
	}
	return commerce.EncodeError(err)
}

func errorType(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "task_or_service"
}
