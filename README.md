# Reka

Reka turns your notes into spoken retrieval practice. It reads notes from
your vault, extracts the ideas worth remembering, asks you questions out loud,
grades your spoken answers against the source, and schedules each idea with the
FSRS spaced-repetition algorithm.

Clients are an [Android app](mobile_app/README.md) and an
[Obsidian plugin](obsidian_plugin/README.md); each has its own build. This
repository tracks the server and both clients. The personal release connects your
ChatGPT plan from Android; see [setup and validation](docs/PERSONAL_RELEASE.md).

## Components

The server consists of four independently scalable components, built from three binaries:

| Component | Binary | Role |
|---|---|---|
| **api** | `reka-core api` | Public HTTPS API, sign-in, note sync, practice and audio upload |
| **worker** | `reka-core worker` | Durable jobs: concept extraction, question generation and answer grading |
| **inference** | `reka-inference` | Cloudflare Whisper transcription |
| **commerce** | `reka-commerce` | Cloudflare account balancing and quota bookkeeping (payments disabled) |

```mermaid
flowchart LR
  Client -->|HTTPS via Cloudflare Tunnel| api
  api -->|speech| inference
  worker -->|learning tasks| ChatGPT
  api -->|explanation chat| ChatGPT
  inference -->|admission and usage| commerce
  inference --> WorkersAI[Workers AI]
  api --> PostgreSQL
  worker --> PostgreSQL
  commerce --> PostgreSQL
```

Services talk over gRPC with mutual TLS. Only api, worker and commerce use the
database. Inference holds the Workers AI credentials and spreads calls across
several Cloudflare accounts by neuron usage.

## Quick start

Requirements: Go 1.26, PostgreSQL 16 server tools, FFmpeg, and Docker.

```sh
make test          # all tests against a disposable PostgreSQL
make build         # bin/reka-core, bin/reka-inference, bin/reka-commerce
make images        # container images
```

No test makes a paid provider call.

## Documentation

| Topic | Document |
|---|---|
| How the system fits together | [Architecture](docs/ARCHITECTURE.md) |
| Local setup and testing | [Development](docs/DEVELOPMENT.md) |
| Running it on Kubernetes | [Deployment](docs/DEPLOYMENT.md) |
| Every setting | [Configuration](docs/CONFIGURATION.md) |
| HTTP endpoints | [API](docs/API.md) |
| Extraction, questions, grading and FSRS | [Learning](docs/LEARNING.md) |
| Prices, payments and refunds | [Billing](docs/BILLING.md) |
| Schema and migrations | [Database](docs/DATABASE.md) |
| Traces, logs and dashboards | [Observability](docs/OBSERVABILITY.md) |
| Terms | [Glossary](docs/GLOSSARY.md) |

See [CONTRIBUTING](CONTRIBUTING.md) before opening a change.
