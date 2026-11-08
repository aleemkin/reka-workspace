// Package jobs implements a durable, transactional background job queue and worker runner
// backed by PostgreSQL persistence.
//
// # Architectural Principles
//
// Background tasks (such as LLM note concept extraction, question pool generation,
// and async oral attempt evaluation) are executed asynchronously through a durable,
// crash-resilient queue:
//
//  1. Durability: Every job is persisted into PostgreSQL with a unique ULID, job kind,
//     and JSON payload prior to execution. If the process is terminated mid-execution,
//     no job data is lost.
//  2. Deduplication: Active duplicate jobs with identical dedupe_key values are prevented
//     by a partial unique index (WHERE dedupe_key IS NOT NULL AND status IN ('queued', 'running')),
//     preventing wasteful redundant LLM invocations during rapid syncs.
//  3. Priority Pools: Workers are segregated across three execution priority levels:
//     - Priority 0 (Interactive): Time-sensitive user operations (speech transcription, grading).
//     - Priority 1 (Background): Note conceptual indexing and question pool synthesis.
//     - Priority 2 (Maintenance): Janitor sweeps, database backups, audio purge.
//  4. Lease & Heartbeat Protocol: Workers lease jobs with a 5-minute timeout and maintain
//     heartbeats every 30 seconds. If an unhandled panic or power loss kills a worker,
//     orphaned jobs with expired leases are automatically reclaimed and retried.
//  5. Exponential Backoff with Jitter: Failed jobs retry with jittered exponential delay
//     (5s * 2^attempts clamped to 1 hour) up to a maximum of 8 attempts before entering
//     dead_letter status.
//
// # Thread Safety
//
// JobQueue and Runner are safe for concurrent use across multiple goroutines.
package jobs
