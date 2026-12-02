# Reka development guide

## 1. Local Development Setup

### 1.1 Prerequisites
- **Go**: Version 1.27.4 or later
- **Node.js**: Version 22.x or later with npm
- **Docker & Docker Compose**: For containerized dependencies
- **OpenSSL**: For local credential key generation
- **Optional**: `helm`, `kubeconform`

### 1.2 Automated Dev Environment
The fastest way to run all Reka components locally is:

```bash
./scripts/dev.sh
```

The launcher runs PostgreSQL, CouchDB, a local S3 emulator, and deterministic AI responses in Compose. It builds the Go binaries and runs `reka-api migrate`. Four host processes use the same commands as Helm:

- `reka-api api` serves `http://localhost:8080` with a probe on port 8081.
- `reka-transcribe` consumes recording jobs with a probe on port 8082.
- `reka-learning worker` consumes learning jobs with a probe on port 8083.
- `reka-learning ingest` follows CouchDB with a probe on port 8084.

Use `REKA_DEV_TTS=1 make dev` to add Pocket TTS.

### 1.3 Running the Obsidian Plugin Locally
In a separate terminal:
```bash
cd obsidian
npm install
REKA_BASE_URL=http://localhost:8080 npm run dev
```

Point an Obsidian vault to this directory by creating a symlink in `<vault>/.obsidian/plugins/reka` pointing to `reka-workspace/obsidian`.

---

## 2. Test Execution & Quality Gates

Reka maintains a multi-tiered test strategy:

```bash
# 1. Fast unit tests (pure domain logic, FSRS math, evaluation policies)
make test-unit

# 2. Static code analysis and vet
make vet
make lint

# 3. Architecture boundary enforcement
go test -v ./tests/architecture/...

# 4. Integration test suite with ephemeral databases
# Uses scripts/test-postgres.sh and scripts/test-couchdb.sh
make test

# 5. Full test suite with Go Race Detector
make race

# 6. Helm chart template validation
make chart-test

# 7. End-to-end multi-service test
go test -v ./tests/e2e/...
```

---

## 3. Configuration & Environment Variables

| Workload | Variables | Purpose |
| --- | --- | --- |
| API, ingestion, learning, transcription | `DATABASE_URL`, `CORE_DB_MAX_CONNS`, `PROBE_ADDR` | PostgreSQL DSN, pool size, and internal probe listener. Helm connects to `reka-postgres` inside K3s (`sslmode=disable`). |
| API and ingestion | `COUCHDB_URL`, `COUCHDB_USER`, `COUCHDB_PASSWORD` | Replication and change-feed access. |
| API and learning | `CHATGPT_CREDENTIAL_KEY` | Base64-encoded 32-byte key for stored account credentials. The API also uses it for sessions. |
| API and transcription | `RECORDINGS_ENDPOINT`, `RECORDINGS_BUCKET`, `RECORDINGS_ACCESS_KEY_ID`, `RECORDINGS_SECRET_ACCESS_KEY` | S3-compatible recording endpoint and workload-scoped credentials. |
| API | `HTTP_ADDR`, `PUBLIC_BASE_URL`, `TTS_URL`, `TRUSTED_PROXY_CIDRS` | Private HTTP listener and trusted upstreams; the public production origin must use HTTPS. |
| API | `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL`, `NATIVE_CLIENTS` | Native and browser sign-in. |
| API | `AUDIO_MAX_BYTES`, `AUDIO_PER_TENANT` | Upload size and number of outstanding grants per learner. Defaults are 32 MiB and one grant. |
| Learning | `WORKER_INTERACTIVE`, `WORKER_BACKGROUND` | Per-queue concurrency. Set one to zero for a single-queue workload. |
| Transcription | `WORKERS_AI_ACCOUNTS_FILE`, `WORKERS_AI_SPEECH_MODEL`, `AUDIO_CONCURRENCY` | Workers AI credential file, model, and per-replica transcription concurrency. |
| Application workloads | `OTEL_EXPORTER_OTLP_ENDPOINT` | Optional OpenTelemetry Collector. |

The local launcher enables loopback development login and points `REKA_DEV_AI_URL` and `WORKERS_AI_BASE_URL` at the deterministic fixture server.

---

Production uses Cloudflare HTTPS with a private HTTP origin on port 8080 and probes on 8081. Local development uses loopback HTTP without certificate setup. HTTP plugin origins are accepted only by the development watch build (`npm run dev`) and only for loopback hosts; release builds require HTTPS. Development login also requires a loopback listener and same-origin loopback requests.
