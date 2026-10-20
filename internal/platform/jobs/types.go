// Package jobs defines the execution interfaces and handlers for the River background queue.
package jobs

import (
	"context"
)

// Handler processes a background job payload of a specific task kind.
type Handler func(ctx context.Context, payload []byte) error
