# Architecture

Reka has two services and one PostgreSQL database. Core runs API and worker
processes from one binary; Inference is a separate binary and security boundary.

```text
Obsidian -- HTTPS / Tunnel --> Core API -- mTLS --> Inference --> Workers AI Whisper
                                 |  ^                 |
                                 |  +-- admission ----+
                             PostgreSQL
                                 |
                             Core worker

Core API + worker -- HTTPS --> ChatGPT
```

## Ownership

- **Core API:** authentication, notes/publishing, pending practice attempts,
  synchronous bounded STT orchestration, results, payment routes and private
  AI admission. Google, Razorpay and checkpoint keys belong only to Core.
- **Core worker:** PostgreSQL jobs for extraction, questions, grading and FSRS.
  Learning prompts and validation run in process using each user's encrypted
  ChatGPT connection. API performs token admission and streams explanation chats.
  API and worker share domain code and transactional data ownership.
- **Inference:** Whisper and Cloudflare HTTP calls. Workers AI tokens belong
  only here. It cannot query Core SQL. Pure learning tasks live in `internal/learning`.
- **Plugin:** explicit publishing, recording/playback, native source navigation,
  device TTS and results. It holds a revocable user session, never provider keys.

Billing is a Core module (`internal/core/billing`), not another service.
Core calls it directly; related holds, attempts and queued jobs share transactions.
Inference uses six narrow Admission RPCs: configuration, checkpoint lookup/latest,
reservation, settlement and failure reporting. Payment/admin operations are local.
Reservations include tenant, job claim, tariff, logical operation and fingerprint.

Core's module queries use GORM on one shared PostgreSQL pool. One concrete store
binds module queries to a transaction; GORM and explicit queue/accounting SQL share
that connection. Models preserve the existing schema, integer flags and explicit
millisecond timestamps. SQL migrations own schema changes. GORM does not migrate
at startup, and there is no SQL query code generator or generic repository layer.

A Core admission outage prevents new provider dispatch. Unknown upstream outcomes
are persisted for recovery; they are not silently replayed. Startup/readiness does
not recursively depend on the other service. Workload health and runtime provider
availability are separate concerns.

## Durable workflows

Publishing commits immutable note revisions and extraction jobs together. Workers
claim with `SKIP LOCKED`, leases and fencing tokens. Core checkpoints completed
ChatGPT Responses before domain writes. Inference reserves Workers AI speech quota
before dispatch, then settles measured usage. Core validates
source relationships again before committing concepts, evaluations and FSRS.

Practice acquisition first returns the valid pending attempt under a vault lock.
A partial unique index enforces one `awaiting_input` attempt per vault. Closing the
client does not grade it. Skip resolves its particular attempt idempotently.
Source invalidation cancels stale pending questions. Submission claims ownership
before STT; transcript, grading job and hold transfer commit together. Accepted
answers can grade while a new question is displayed.

Generation happens outside SQL transactions; rotating OAuth refreshes serialize
under a short-lived connection-row lock. Jobs are at least once; committed
learning effects are fenced/idempotent. External model execution is not exactly
once. Money uses integer units, an immutable double-entry journal and durable
payment/webhook identities. Account quotas include outstanding reservations across
all replicas, not process-local counters.

## Operations

Helm deploys API, worker and inference independently, with private mTLS, probes,
resource limits, graceful drains and default-deny NetworkPolicies. PostgreSQL stays
outside the chart. Only the tunnel reaches public API HTTPS; admission is private.
One official Collector agent per node forwards OTLP and container logs to Grafana
Cloud. Backups use PostgreSQL tools and encrypted restic storage with restore tests.
One VM remains a single failure domain; replica counts do not create node HA.

Keep boundaries in Go internal packages. Add another service or infrastructure
component only for a concrete security, ownership or workload requirement.

## Core source layout

`cmd/reka-core` parses commands and flags. `internal/core/app` opens shared
dependencies and wires API, worker, and billing startup in separate files; it
also owns startup failure cleanup and graceful shutdown.

Workflows live in feature packages directly under `internal/core`:

- `auth` and `vault` own login, sessions, vault access, and learning settings.
- `notes` owns publishing, immutable revisions, extraction jobs, and concept
  reconciliation.
- `practice` owns session acquisition, answer submissions, results, question
  generation, and evaluation jobs. These use separate service and worker types.
- `ai`, `speech`, and `billing` own their provider and accounting operations.

`httpapi` owns route registration, handlers, JSON, and SSE. Feature packages
do not import HTTP adapters or application startup. `jobs` provides the shared
queue, leases, retries, and runner; feature workers register their handlers when
the application is wired.

`store` owns persistence models and queries, while `domain` contains pure
algorithms and shared domain primitives. Neither imports feature workflows.
Workflows coordinating multiple repositories keep a `*store.Store` and use
`WriteTx` to obtain a scoped Store: all repositories, explicit SQL, and queued
jobs inside that callback use the same transaction. Provider calls remain
outside these transactions. Billing retains
its own ledger operations and shares the caller's transaction for hold transfer.
