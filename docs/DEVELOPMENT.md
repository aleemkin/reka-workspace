# Development

Use Go 1.26.11 (or a newer patched release), Node 22+, FFmpeg and Docker Compose. Helm 3/kubeconform are needed
for chart validation; protobuf generation uses the pinned tools below.

## Local run

```sh
make dev
```

This starts PostgreSQL and the development-only fake Workers AI HTTP endpoint
through Compose, builds two binaries, creates local mTLS certificates, migrates
the local database and runs Core API/worker plus Inference. Ctrl+C stops the Go
processes; `docker compose down` stops dependencies and retains the database.
`COMPOSE='podman compose' make dev` also works when that Compose provider is installed.

Development listeners bind only to loopback. Development login is registered
only with `REKA_DEVELOPMENT=1` and a validated loopback origin/listeners; it
issues a local 24-hour fixture session. This mode is not enabled by the chart.
The fake provider supplies fixture Whisper transcripts. Language tasks use a
connected ChatGPT account; publishing requires that connection and may consume its
allowance. `make dev` creates a persistent owner-only credential key in
`.secrets/dev/chatgpt.key`. Preserve it with the development database. Automated
tests inject fake language providers and require no provider credentials.

For the plugin:

```sh
cd obsidian_plugin
npm ci
REKA_BASE_URL=https://localhost:8443 npm run dev
```

Trust `.secrets/dev-pki/ca.crt` in the development machine's certificate store
before using Obsidian against local HTTPS. Do not disable TLS verification.
Install `main.js`, `manifest.json` and `styles.css` under your test vault's
`.obsidian/plugins/reka/`. A loopback plugin build uses development login;
ordinary builds target `https://reka.aleemk.in` and use Google/PKCE.
Never publish a loopback development bundle as the hosted release.

To use real providers, run the same two binaries with explicit environment
configuration from `.env.example`, real account files and Google registration.
Leave development mode off. Keep API and Inference probe ports distinct locally.

## Checks

```sh
make test          # disposable PostgreSQL; external providers are fake
make test-unit     # no database
make race          # backend race detector with PostgreSQL
make lint          # vet/staticcheck/deadcode
make build
make chart-test    # Helm regression tests, lint and kubeconform: none/cloud
cd obsidian_plugin
npm run build
npm test
npm run test:core  # actual publisher/auth against Core and PostgreSQL
npm run package
```

Tests use local PostgreSQL tools if installed; otherwise the helper runs an
isolated Docker/Podman PostgreSQL 16 container. `REKA_TEST_POSTGRES_DSN` overrides
this with an existing isolated test database. Tests use separate schemas and do
not reset production data. `make clean` removes generated builds, not source or keys.

## Changing contracts

- **SQL:** add numbered forward migrations under `internal/core/store/postgres/migrations`.
  Update `billing/bootstrap.CoreSchemaVersion` when the schema changes. Map GORM
  fields to the existing columns and run the PostgreSQL integration tests after
  editing models/queries. Keep explicit update columns and transaction bindings.
- **Billing schema:** retain the existing migration history under
  `internal/core/billing/migrations`. `reka-core migrate` applies both and activates.
- **RPC:** edit `internal/contracts/rpc/v1/*.proto`, run `make generate` using
  buf 1.50.0, protoc-gen-go 1.36.12 and protoc-gen-go-grpc 1.5.1.
- **Task JSON/prompts:** preserve persisted task/tariff snapshots. Bump the task
  contract version for an incompatible change; never relabel old jobs/checkpoints.

Tests belong near the behavior they protect: algorithms in domain packages;
transactions/authorization in PostgreSQL integration tests; remote contracts in
Inference/admission tests; complete fake-provider flow in `internal/e2e`.
Use `tools/modelbench` for intentional model changes, separately from refactors.
