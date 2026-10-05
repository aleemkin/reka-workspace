package llm

import "context"

const DefaultTaskVersion = "learning-v6"

type taskVersionKey struct{}

func WithTaskVersion(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, taskVersionKey{}, version)
}
func TaskVersion(ctx context.Context) string {
	if version, ok := ctx.Value(taskVersionKey{}).(string); ok && version != "" {
		return version
	}
	return DefaultTaskVersion
}
