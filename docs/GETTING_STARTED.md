# Working from the standalone workspace

For a guided code tour and workflow diagrams, read [developer onboarding](ONBOARDING.md) and the [domain glossary](GLOSSARY.md).

You can move or copy this whole directory to a new location and open it as the
project root. No original `services/`, `shared/`, `deploy/` or parent Go module is
needed. The five Go modules use the shared Contracts and Platform modules within this folder;
external Go dependencies still download normally. Splitting into separately
published repositories is a later source-control step.

Install Go 1.26, Python 3.11 or newer, Make and binutils (`file`, `readelf`). Docker
with Compose is needed for container/observability checks. Native PostgreSQL tests
need a disposable database and `psql`. The production host uses Ubuntu 24.04,
K3s and PostgreSQL 16.

```sh
make postgres-test
make build
make standalone-check
```

`standalone-check` copies only source into a temporary location outside this
repository, excludes operator files and data, then runs checks/builds. For
PostgreSQL coverage uses a disposable local server by default. Set
`REKA_TEST_POSTGRES_DSN` to use an existing isolated test server. Local socket/network test listeners need to be allowed by your sandbox.

Open `reka-core/`, `reka-inference/`, `reka-commerce/` or `reka-deploy/` to focus on
one component. `go.work` enables coordinated development. The inference module
produces two independently deployed binaries: LLM and Whisper.

To build static AMD64 and ARM64 archives with checksums:

```sh
make release-artifacts
```

These are cross-build checks. ARM64 production still requires integration/load
validation on an actual ARM host. See [portable deployment](../reka-deploy/docs/PORTABILITY.md).

For generated RPC code install `protoc` 33.0, `protoc-gen-go` 1.36.12 and
`protoc-gen-go-grpc` 1.5.1 on your PATH, then run `make generate`. Generated Go
files are included, so these tools are not required for ordinary builds.

For local traces and logs run [the observability instructions](../reka-deploy/observability/README.md).
The stack contains OpenTelemetry Collector, Grafana, Tempo and Loki. There is no
Prometheus deployment; metrics export/storage is deliberately disabled for now.

For a hosted instance follow [the deployment runbook](../reka-deploy/README.md).
It covers protected secret templates, exact OAuth/Tunnel routes, image digests,
explicit schema migration and activation, certificate renewal, encrypted R2 backups and restore
checks. Billing stays shadow until reconciliation and recovery pass. No cloud
purchase, remote deployment, provider call or payment is part of local validation.

Other references:

- [HTTP API](../reka-core/docs/API_SPEC.md)
- [Database schema](../reka-core/docs/DATABASE_SCHEMA.md)
- [FSRS and evaluation](../reka-core/docs/FSRS_AND_EVALUATION.md)
- [Commercial operations](../reka-core/docs/COMMERCIAL_OPERATIONS.md)
- [Service boundaries](../reka-deploy/docs/ARCHITECTURE.md)
- [Repository publication](../reka-deploy/docs/REPOSITORY_CUTOVER.md)
- [Validation and rollout gates](../reka-deploy/docs/VALIDATION.md)
