# Development

## Requirements

- Go 1.26.10 or a newer patched release
- PostgreSQL 16 server tools (`initdb`, `pg_ctl`) for the test suite
- FFmpeg on `PATH` (audio decoding fallback)
- Docker with Buildx for images
- Optional: Helm 3 and kubeconform for chart tests, buf for protobuf generation

## Build and test

```sh
make test         # every package against a disposable PostgreSQL
make test-unit    # fast tests that need no database
make race         # race detector, with PostgreSQL
make lint         # go vet, staticcheck and deadcode
make build        # bin/reka-core, bin/reka-inference, bin/reka-commerce
make chart-test   # helm lint and kubeconform in every observability mode
make images       # container images via docker buildx bake
make check-sql    # verify committed sqlc output matches schema and queries
make load-test    # local HTTP workload with k6 and fake providers
make clean        # remove generated server/client builds and caches
```

`scripts/test-postgres.sh` starts a throwaway PostgreSQL server, runs the given
command (default `go test ./...`) with `REKA_TEST_POSTGRES_DSN` set, and deletes
it afterwards. To use an existing server instead, set `REKA_TEST_POSTGRES_DSN`.
Each test gets its own schema. Database tests fail, rather than skip, when no
database is available.

Tests never call paid providers. Workers AI, Razorpay and Google are replaced by
local HTTP fakes. `internal/e2e` runs API-side services, a job runner, inference and commerce
together over mTLS against a fake Workers AI, from extraction through spoken
practice, grading, billing, and scheduling.

## Run locally

When running services as separate local processes, assign different probe ports:
Commerce `PROBE_ADDR=:8083`, inference `PROBE_ADDR=:8082`, and Core
`PROBE_ADDR=:8081`. In Kubernetes each pod has its own network namespace.

1. Create a database and certificates:

   ```sh
   createdb reka
   make dev-certs                  # writes .secrets/dev-pki
   cp .env.example .env            # then edit
   ```

2. Keep Workers AI credentials under `secrets.workersAIAccounts` in
   `.secrets/secrets.yaml` (see [the example](../deploy/secrets.example.yaml)).
   Local services and modelbench read that same file; no separate accounts copy
   is needed. Helm mounts isolated JSON projections for each deployed service.

3. Apply the schemas and activate the database:

   ```sh
   set -a; . ./.env; set +a
   bin/reka-core migrate
   bin/reka-commerce migrate
   bin/reka-commerce activate
   ```

4. Start each service with its own certificate (see `.env.example`):

   ```sh
   PROBE_ADDR=:8083 RPC_CERT_FILE=.secrets/dev-pki/commerce/tls.crt RPC_KEY_FILE=.secrets/dev-pki/commerce/tls.key RPC_LISTEN=:9093 bin/reka-commerce serve
   PROBE_ADDR=:8082 RPC_CERT_FILE=.secrets/dev-pki/inference/tls.crt RPC_KEY_FILE=.secrets/dev-pki/inference/tls.key bin/reka-inference
   RPC_CERT_FILE=.secrets/dev-pki/core/tls.crt RPC_KEY_FILE=.secrets/dev-pki/core/tls.key bin/reka-core serve
   ```

The api listens on `https://localhost:8443`. Language model and speech calls use
your real Workers AI accounts and are billed by Cloudflare.

## Where tests belong

Prefer tests that drive real services and HTTP handlers against PostgreSQL. Keep
focused unit tests for algorithms and risky edge cases.

| Behavior | Location |
|---|---|
| Public API, tenant isolation, billing pages | `internal/core/tests/integration/httpapi` |
| Job dispatch, evaluation commits, stale leases | `internal/core/tests/integration/worker` |
| Money, holds, refunds, journal invariants | `internal/commerce/accounting` |
| Account selection, cooldowns, neuron settlement | `internal/commerce/workersai` |
| Workers AI requests, failover, replay | `internal/inference/workersai` |
| Prompts, validation and repair loops | `internal/inference/tasks/...` |
| FSRS and grading policy | `internal/core/domain/...` |
| Cross-service flow | `internal/e2e` |
| Package boundaries | `internal/archtest` |

`internal/core/testkit` builds a persisted learning graph (user, vault, note,
concept, question, attempt) so a test sets up only what its scenario needs:

```go
fixture := testkit.NewLearning(t, testdb.Open(t))
fixture.Attempt.FeedbackMode = "immediate"
fixture.BuildAttempt()
```

Fakes belong only at external boundaries: `internal/core/testkit/fakes` for the
learning and speech clients, and `internal/inference/testkit` for task-level
provider calls. Use channels and context deadlines rather than sleeps to wait
for effects; keep separate database pools when a test models separate processes.

## Changing contracts

Practice selection, history, and analytics queries live in
`internal/core/store/practice/queries/*.sql`. `sqlc.yaml` checks these against
Core's real migration files and generates the committed Go files alongside them.
Run `make generate-sql` after editing queries or their schema; CI runs
`make check-sql` to reject stale generated output. The generator is pinned to
sqlc 1.31.1 and fetched with `go run`; ordinary builds need no generator.
Repositories bind generated queries to their existing pool or transaction and
retain domain-to-storage conversions. Attempts, evaluations, and review-log
writes continue to use their existing repositories during incremental adoption.

For concurrent sync, practice, and audio regression workloads, see
[the load-test guide](../tools/loadtest/README.md). Its providers are fake and
results are written under `.generated/loadtest`.

- **Protobuf:** edit `internal/contracts/rpc/v1/*.proto`, run `make generate`,
  and commit the generated files with the change.
- **Learning tasks:** prompts, JSON shapes and validators live in
  `internal/inference/tasks`. When any of them change incompatibly, bump
  `learning.TaskVersion`; queued jobs keep the version they were created with.
- **Database:** add a new numbered migration under
  `internal/core/store/postgres/migrations` or a new version in
  `internal/commerce/migrations`, and update `bootstrap.CoreSchemaVersion` when
  Core's version changes.

## Evaluating models

`tools/modelbench` runs the production tasks against Workers AI models on
synthetic cases. Use it before changing the task routing; see its
[README](../tools/modelbench/README.md).

## Protobuf tools

Install buf 1.50.0, protoc-gen-go 1.36.12, and protoc-gen-go-grpc 1.5.1 on
PATH, then run `make generate`. Generated sources are committed; ordinary builds
need only Go. A focused database check can be run with:

```sh
./scripts/test-postgres.sh go test ./internal/core/jobs ./internal/commerce/...
```

The chart regression tests check secret isolation, migration ordering, internal
probes, and rejection of invalid hostnames, images, task ceilings, memory limits,
and connection budgets. `make chart-test` also validates rendered Kubernetes
resources in every observability mode. Schema downloads require network access.
cert-manager CRDs are not part of the Kubernetes schema catalog; their resources
are checked by chart regressions but skipped by kubeconform. Install and renewal
against a real cluster are separate deployment acceptance checks.
