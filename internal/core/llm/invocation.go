package llm

import (
	"context"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/contracts/learning"
)

// TaskIdentity returns the accounting identity for a learning task. Inference
// chooses the model and assigns logical call IDs to each generation attempt.
func TaskIdentity(ctx context.Context, purpose string) invocation.Identity {
	identity, _ := invocation.FromContext(ctx)
	identity.Purpose = purpose
	return identity
}

type taskVersionKey struct{}

func WithTaskVersion(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, taskVersionKey{}, version)
}
func TaskVersion(ctx context.Context) string {
	if version, ok := ctx.Value(taskVersionKey{}).(string); ok && version != "" {
		return version
	}
	return learning.TaskVersion
}
