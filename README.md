# Reka workspace

Reka is developed as five Go modules under `go.work`, plus the Python and configuration deployment directory. These are six source boundaries; deployment does not need an artificial Go module. Independent repository publication and versioning are deferred while the interfaces evolve.

| Directory | Owns |
| --- | --- |
| [reka-core](reka-core/README.md) | HTTPS API, identity, learning domain, FSRS, deterministic grading and durable jobs |
| [reka-inference](reka-inference/README.md) | Learning prompts, validation and repair; Gemini and Workers AI adapters |
| [reka-commerce](reka-commerce/README.md) | PostgreSQL accounting, provider quotas, Razorpay, reconciliation and refunds |
| [reka-contracts](reka-contracts/README.md) | Versioned protobuf APIs, transport DTOs and typed Commerce client |
| [reka-platform](reka-platform/README.md) | mTLS gRPC, telemetry, health checks and schema-version checks |
| [reka-deploy](reka-deploy/README.md) | Kubernetes manifests, secrets, backup/recovery and release tooling |

Client applications live in [mobile_app](mobile_app/README.md) (Android reading and spoken practice) and [obsidian_plugin](obsidian_plugin/README.md) (account-owned vault registration and note publishing). They have independent build tools and are not Go modules.

Core, LLM, Whisper and Commerce run as four independently scalable processes. Only Core and Commerce access PostgreSQL. Service calls use typed protobuf RPCs over mTLS. Core forwards Razorpay webhook bytes unchanged; Commerce verifies the signature before parsing.

```mermaid
flowchart LR
  User -->|HTTPS| Core
  Core -->|learning tasks| LLM
  Core -->|audio| Whisper
  Core -->|billing / raw webhook| Commerce
  LLM -->|admission and settlement| Commerce
  Whisper -->|speech allowance| Commerce
  LLM --> Gemini
  Whisper --> WorkersAI
  Commerce --> Razorpay
  Core --> PostgreSQL
  Commerce --> PostgreSQL
```

Start with [developer onboarding](docs/ONBOARDING.md), the [domain glossary](docs/GLOSSARY.md), and [contribution guidelines](CONTRIBUTING.md).

Use Go 1.26, Python 3, PostgreSQL server/client tools and FFmpeg for the full suite:

```sh
make test-fast                     # deterministic checks without PostgreSQL
make postgres-test                 # disposable PostgreSQL: Go tests, vet, deployment tests
./scripts/test-postgres.sh make race
make build
```

An existing isolated test server can be supplied through `REKA_TEST_POSTGRES_DSN`. Integration tests fail when PostgreSQL is unavailable; they do not silently fall back to SQLite. No tests require paid provider calls.

Runtime constructors never migrate schemas. Initialize a fresh database explicitly:

```sh
bin/reka-server db migrate
bin/reka-commerce db migrate
bin/reka-commerce db activate
```

All commands read `DATABASE_URL`. Startup rejects absent or incompatible schema versions. The Kubernetes initialization Job runs the same sequence before runtime Deployments. SQLite, legacy database import, native Whisper, inference Unix sockets, LAN signaling and automatic public certificate generation are retired. Telemetry still uses its Unix socket, and Core retains bounded FFmpeg/audio preprocessing.

Read [architecture](reka-deploy/docs/ARCHITECTURE.md) for transaction boundaries, task versioning and timeout policy, and [deployment](reka-deploy/README.md) for operator instructions. Billing defaults to shadow mode and automatic scaling remains opt-in. `make standalone-check` checks a copied workspace; `make release-artifacts` builds local archives without publishing them.

Deployment observability uses `observability.mode`: `none` (default, 4 GiB),
`local` (8 GiB, self-hosted Tempo/Loki/Grafana), or `cloud` (4 GiB, Collector
sidecars and gateway exporting scrubbed traces/logs to an external SaaS).
See [telemetry setup](reka-deploy/observability/README.md) for endpoint and secret
configuration.
