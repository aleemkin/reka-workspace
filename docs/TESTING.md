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

The HTTP lifecycle uploads a note and audio, invokes the real evaluation service using a fake judge, advances FSRS, flags the persisted evaluation and reads the resulting review through HTTP. The worker suite separately exercises queue dispatch, broadcasts, duplicate delivery and independent database pools. Fakes belong at external provider/payment boundaries; application services and repositories remain real.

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

[Job fixtures](../reka-core/internal/jobs/fixtures_test.go) construct an isolated schema, repository, queue and runner. Tests register handlers and start/stop runners explicitly so cancellation, restart and drain behavior remains visible. Runner lifecycle and drain tests live together in [runner_test.go](../reka-core/internal/jobs/runner_test.go); tracing and private scaling/commerce tests keep their own responsibilities. Commerce engine fixtures reuse the platform schema helper and return its DSN for tests requiring independent pools.

## Timing and concurrency

Prefer channels for synchronization and bounded context deadlines for failure paths. Keep multiple database pools in tests that claim to represent separate processes. Avoid sleeps used only to wait for an expected effect. A test claiming to exercise blocked database cleanup must actually occupy the available connection; merely opening a transaction in a larger pool does not block cleanup.

Audio admission retains its ten-second production renewal interval and thirty-second lease. Its private construction helper accepts the renewal interval so the PostgreSQL lease-loss test uses 25 milliseconds, observes cancellation and still exercises real database renewal. The public runtime constructor always supplies the production interval. This removes the intentional ten-second wait without weakening fleet capacity or lease-loss assertions. Database contention tests retain their real admission deadline.

## Scope of this cleanup

Removed duplicate CRUD walkthroughs for questions, notes/vaults, users/tokens, jobs/flags and Store accessor checks, plus a broadcaster test already covered by real evaluation. Consolidated learning graph setup across ingestion, generation, evaluation, concurrent evaluation, practice selection, reconciliation, hosted audio, job tariff snapshots and the HTTP lifecycle. User-only setup is shared by sync and vault suites; empty-vault practice setup uses the same builder. Retained numerical schedule precision, review-log voiding, audio take/confidence persistence, transaction binding/rollback, security configuration, money and concurrent lease regressions. A repository test is retained when it checks one of these distinctive guarantees.

No fixed percentage reduction is required. Do not delete financial, security or concurrency checks to meet a test-size target, or split one readable scenario into many files to satisfy an arbitrary line limit.
