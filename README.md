# Reka

Reka turns selected Obsidian notes into source-grounded spoken practice:
**publish → extract concepts → generate questions → answer aloud → grade → schedule with FSRS**.

Two Go services run as three application Deployments on Kubernetes:

| Process | Binary | Responsibility |
|---|---|---|
| API | `reka-core api` | HTTPS, Google/PKCE login, publishing, practice/audio, billing and private AI admission |
| Worker | `reka-core worker` | ChatGPT extraction, question generation, grading and FSRS scheduling |
| Inference | `reka-inference` | Whisper and Workers AI dispatch; holds Cloudflare tokens, has no SQL |

Core owns PostgreSQL, the durable queue, financial ledger and shared account quotas.
Inference requests admission and reports usage through Core's private mTLS gRPC
endpoint. API calls speech inference over mTLS; Core calls ChatGPT directly using
each user's encrypted connection. Cloudflare Tunnel exposes only
Core's HTTPS API. Production uses Helm/Kubernetes; Compose is for development.

The [Obsidian plugin](obsidian_plugin/README.md) is the client. It publishes
notes, records answers, reads questions/feedback using device TTS, displays
results and opens original source notes. Unanswered questions resume across
restarts/devices. The standalone Flutter app and Commerce service are removed.
Actual microphone/TTS behavior needs verification on the intended devices.

## Work locally

Requirements: Go 1.26.11 or a newer patched release, Node 22+, FFmpeg, Docker with Compose.

```sh
make dev                 # local database + fake speech + API/worker + inference
cd obsidian_plugin
npm ci
REKA_BASE_URL=https://localhost:8443 npm run dev
```

Trust the generated development CA for local Obsidian HTTPS; see
[Development](docs/DEVELOPMENT.md). Local speech uses fixture responses; language
tasks need a [ChatGPT connection](docs/CHATGPT.md). Automated tests fake both providers.

## Check and build

```sh
make test                # PostgreSQL integration/unit tests; fake providers
make build               # two binaries
make chart-test          # Helm + Kubernetes schema checks
make images              # Core, Inference and backup images
cd obsidian_plugin
npm run build
npm test
npm run package
```

`make test` uses local PostgreSQL tools or an isolated Docker/Podman container.
Set `REKA_TEST_POSTGRES_DSN` to supply an isolated test database instead.

## Reference

- [Architecture](docs/ARCHITECTURE.md): responsibilities and failure handling
- [Development](docs/DEVELOPMENT.md): local commands, tests and generators
- [Deployment and recovery](docs/DEPLOYMENT.md): Kubernetes and the migration cutover
- [Configuration](docs/CONFIGURATION.md): environment and Helm settings
- [HTTP/RPC contracts](docs/API.md), [learning](docs/LEARNING.md), [billing](docs/BILLING.md)
- [Database](docs/DATABASE.md), [observability](docs/OBSERVABILITY.md)

See [Contributing](CONTRIBUTING.md) before changing learning, money or concurrency rules.
