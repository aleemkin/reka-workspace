# Testing guide

Prefer real service and HTTP workflows with isolated PostgreSQL schemas. They exercise persistence, ownership, validation and response behavior together and survive internal refactors. Keep focused unit tests for algorithms and risky edge cases that a broad workflow cannot diagnose precisely. Test value comes from the failures prevented and the cost of maintaining the test, rather than a fixed unit/integration ratio or a line-count target.

## Running tests

```sh
make test-fast
./scripts/test-postgres.sh go test ./reka-core/tests/integration/worker/...
./scripts/test-postgres.sh go test ./reka-core/tests/integration/httpapi/...
make postgres-test
./scripts/test-postgres.sh make race
make build
```

`test-fast` runs deterministic domain, practice selection, HTTP utility, pricing and inference-task tests without a database. It is a focused feedback loop. `postgres-test` still runs every Go package, architecture checks, vet and deployment tests. Tests requiring a database fail when it is unavailable; there are no silent skips. Use `-count=1` on a focused `go test` command to measure an uncached run. Database startup, compilation, package concurrency and machine load all affect total duration.

For unused-code reviews, run Staticcheck and the Go `deadcode` tool across all modules, including tests:

```sh
staticcheck ./reka-core/... ./reka-inference/... ./reka-commerce/... ./reka-contracts/... ./reka-platform/...
deadcode -test ./reka-core/... ./reka-inference/... ./reka-commerce/... ./reka-contracts/... ./reka-platform/...
```

The cleanup was checked with Staticcheck 2026.2.2 and `golang.org/x/tools/cmd/deadcode` v0.52.0. A scan rooted only at server commands misses tests in other packages. Review callers and dependency boundaries before deleting exported symbols. Keep provider doubles in test-support packages; test active workflows through their production entry points. Removing a learning JSON or validation fallback requires a new task version, regenerated protobuf bindings and preservation of existing job snapshots.

## Where tests belong

| Behavior | Home | Keep because |
| --- | --- | --- |
| Public learning lifecycle, billing and isolation | [HTTP integration](../reka-core/tests/integration/httpapi/handlers_test.go) | Verifies externally visible behavior across layers |
| Background dispatch, evaluation, duplicate delivery and stale leases | [worker integration](../reka-core/tests/integration/worker/fencing_test.go) | Protects committed state and scheduling under races |
| Money, idempotency, funding lots, refunds and journal invariants | [accounting](../reka-commerce/accounting/accounting_test.go), [refunds](../reka-commerce/accounting/refunds_test.go) | Prevents duplicate credits, lost funds and incorrect settlement |
| FSRS, grading and exact pricing | [FSRS vectors](../reka-core/internal/domain/fsrs/vectors_test.go), [pricing](../reka-commerce/pricing/pricing_test.go) | Needs precise reference values and boundary checks |
| SQL locking, fairness, rollback, precision and migration preservation | Tests beside the relevant `store` package | SQL semantics are independently risky even when normal CRUD is covered |
| Credentials, OAuth/PKCE, diagnostic redaction and TLS | Security tests at the boundary enforcing the guarantee | A small config/probe test can still protect a critical security rule |

Keep the same validation at multiple layers only when each test exercises a different failure mode. Routine insert/get walkthroughs, repository accessor checks and tests that merely count mock calls usually add little after a real workflow already proves the behavior. A test asserting that private content never reaches a provider is a security test and should remain.

The HTTP lifecycle uploads a note and audio, invokes the real evaluation service using a fake judge, advances FSRS, flags the persisted evaluation and reads the resulting review through HTTP. The worker suite separately exercises queue dispatch, broadcasts, duplicate delivery and independent database pools. Fakes belong at external provider/payment boundaries; application services and repositories remain real. Reusable Core clock, ID, typed LLM and ASR doubles live in [testkit/fakes](../reka-core/internal/testkit/fakes/llm.go), and Inference's JSON provider double lives in [internal/testkit](../reka-inference/internal/testkit/provider.go). The architecture check keeps these packages out of every production binary.

## Building scenarios

Use [the shared learning builder](../reka-core/internal/testkit/learning.go) to create only the persisted ancestors needed by the scenario:

```go
fixture := testkit.NewLearning(t, testdb.Open(t))
fixture.Attempt.FeedbackMode = "immediate"
fixture.BuildAttempt()

service := worker.NewService(worker.Config{
    Store: fixture.Store,
    LLMProvider: fakeJudge,
})
// Invoke the service; assert the outcome relevant to this scenario.
```

`BuildUser`, `BuildVault`, `BuildNote`, `BuildConcept`, `BuildQuestion` and `BuildAttempt` each build through their named stage. Use `BuildUser` when the service under test must create the vault, and `BuildVault` for an empty practice queue. Avoid seeding the behavior the test is supposed to exercise. Choose one terminal build per builder. Override only the fields relevant to the scenario before building. IDs are unique, so several scenarios can share one schema within a test. `InVault` reuses a persisted vault and its settings; `OnNote` reuses uploaded content and its current revision. The builder fails on every setup error and does not hide behavior assertions or start background workers. Deliberately malformed ownership graphs should remain explicit in security tests.

Count this shared setup code when measuring test maintenance. Moving setup into a helper does not remove its maintenance cost. Avoid elaborate factories, option DSLs or global registries for one-off scenarios.

## Tables and shared fixtures

Use named table rows when the inputs vary but the action and assertions stay the same. HTTP audio health, billing authentication/CSRF and vault isolation use this pattern. Keep a stateful lifecycle readable in execution order: OAuth exchange, payment reservations and worker shutdown have meaningful intermediate states and should not become a generic endpoint checklist. Each table subtest must have a descriptive name; tables sharing a database run sequentially.

[Task workflows](../reka-inference/internal/tasks/workflows_test.go) share provider setup and success, JSON-repair and retry-exhaustion checks, with typed response assertions in each task row. Extraction and generation additionally test semantic repair. Judge validation normalizes semantic anomalies instead of retrying them, so it does not participate in those cases. [Checkpoint prompt ordering](../reka-inference/internal/tasks/judge/replay_test.go) remains a separate focused regression.

[Job fixtures](../reka-core/internal/jobs/fixtures_test.go) construct an isolated schema, repository, queue and runner. Tests register handlers and start/stop runners explicitly so cancellation, restart and drain behavior remains visible. Enqueue through `EnqueueTx`, then signal `Notify` after successful persistence, following the production transaction boundary. Runner lifecycle and drain tests live together in [runner_test.go](../reka-core/internal/jobs/runner_test.go); tracing, scaling and commerce tests use the same fixture while keeping their own assertions. Commerce engine fixtures reuse the platform schema helper and return its DSN for tests requiring independent pools. Quota tests use a shared ledger opener; the concurrent replica test keeps concurrent construction explicit. Gemini has one [fixture file](../reka-inference/internal/provider/gemini/fixtures_test.go) for real mTLS Commerce and HTTP upstream servers, including the retry-header transport on every API-key slot. HTTP lifecycle and hosted billing/audio tests share one [service/router fixture](../reka-core/tests/integration/httpapi/fixtures_test.go); scenario-specific OAuth and accounting configuration stays at the call site.

## Timing and concurrency

Prefer channels for synchronization and bounded context deadlines for failure paths. Keep multiple database pools in tests that claim to represent separate processes. Avoid sleeps used only to wait for an expected effect. A test claiming to exercise blocked database cleanup must actually occupy the available connection; merely opening a transaction in a larger pool does not block cleanup.

Audio admission retains its ten-second production renewal interval and thirty-second lease. Its private construction helper accepts the renewal interval so the PostgreSQL lease-loss test uses 25 milliseconds, observes cancellation and still exercises real database renewal. The public runtime constructor always supplies the production interval. This removes the intentional ten-second wait without weakening fleet capacity or lease-loss assertions. Database contention tests retain their real admission deadline.

## Coverage after consolidation

| Removed overlap | Workflow that now owns the assertions |
| --- | --- |
| Sync manifest/upload/rename/delete smoke tests | [HTTP lifecycle](../reka-core/tests/integration/httpapi/handlers_test.go) and [tenant isolation](../reka-core/tests/integration/httpapi/tenant_isolation_test.go), including response IDs, paths and persisted archive state |
| Separate vault listing/isolation walkthrough | The same HTTP tenant workflow, with both users' lists checked |
| Reconciliation service walkthrough plus first-extraction worker smoke test | [Ingestion workflow](../reka-core/tests/integration/worker/ingestion_worker_test.go): two extracted concepts, schedules, question jobs, second upload, version increment, source revision, retirement and extraction completion |
| Two independent-replica quota admission/settlement walkthroughs | [Concurrent quota regression](../reka-commerce/quota/postgres_test.go), preserving concurrent pool construction, 20 admissions/replays, initial attribution, measured usage, idempotency and conflicting settlement |
| Separate shadow-mode pricing walkthrough | [Settlement table](../reka-commerce/accounting/invocations_test.go), including unfunded shadow admission, admission-mode snapshots and repeated failure settlement |

Keep direct service authorization and enqueue rollback/tariff snapshots in the sync suite: an HTTP middleware check or a successful upload cannot prove those guarantees. Pure reconciliation tests own matching thresholds and decision combinations; the ingestion workflow owns their persistence and downstream effects. Claim fencing, refund recovery, original-payment ceilings, journal immutability, exact arithmetic and the complete request/job/HTTP/gRPC trace continue to have focused regressions.

Earlier cleanup removed duplicate CRUD walkthroughs and repository accessor checks, and centralized persisted learning graph setup. Count fixture growth when measuring maintenance cost. File count and line count can help locate repetition, but do not replace this coverage comparison. No fixed percentage reduction is required.
