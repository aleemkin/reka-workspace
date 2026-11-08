package jobs

import (
	"context"
	"database/sql"
	"github.com/aleemkin/reka/internal/core/store/postgres"
	"github.com/aleemkin/reka/internal/core/store/system"
)

// Listen wakes idle workers when another process commits an enqueue. Polling
// remains the fallback when the listener is disconnected or work is delayed.
func (q *JobQueue) Listen(ctx context.Context, pool *sql.DB) {
	postgres.Listen(ctx, pool, system.JobsChannel, func(string) { q.Notify() })
}
