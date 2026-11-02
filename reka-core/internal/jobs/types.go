package jobs

import (
	"context"
	"time"
)

const (
	maxBackoff      = time.Hour        // Upper bound on exponential backoff delay between retry attempts
	baseBackoff     = 5 * time.Second  // Base delay: 5s * 2^attempts
	defaultLease    = 5 * time.Minute  // Duration of worker lease; prevents abandoned jobs from running indefinitely
	heartbeatPeriod = 30 * time.Second // Frequency at which a running worker extends its lease in PostgreSQL
)

// Handler represents the worker execution function signature for a specific job kind.
// It receives a cancellation context (aborted on server shutdown) and the raw JSON payload bytes.
type Handler func(ctx context.Context, payload []byte) error
