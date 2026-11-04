# Core architecture

Core owns the public HTTPS API, authentication and tenant authorization, notes and practice state, FSRS scheduling, deterministic grading, and durable jobs. It uses PostgreSQL exclusively. Inference owns learning prompts, output validation and repair loops; Commerce owns payment workflows, provider quotas and accounting.

See the [workspace architecture](../reka-deploy/docs/ARCHITECTURE.md) for service ownership, shared database coordination, transport deadlines and deployment behavior, and the [HTTP API](docs/API_SPEC.md) for public routes.

## Service boundaries

```mermaid
flowchart TD
    Client["Mobile / Obsidian client"] -->|HTTPS| Router
    subgraph Core["Core"]
        Router["Authenticated HTTP API"] --> Services["Domain services"]
        Services --> Repos["Transactional repositories"]
        Services --> Queue["Durable job queue"]
        Queue --> Workers["Fenced workers"]
        Workers --> Repos
        Services --> Speech["Audio decoding, resampling and VAD"]
    end
    Repos --> PG[(PostgreSQL)]
    Workers -->|Typed learning RPCs over mTLS| LLM["Inference: LLM service"]
    Speech -->|Transcription RPC over mTLS| Whisper["Inference: Whisper gateway"]
    Router -->|Typed billing RPCs over mTLS| Commerce["Commerce"]
    LLM -->|Quota and accounting RPCs over mTLS| Commerce
    Whisper -->|Audio admission RPCs over mTLS| Commerce
    Commerce --> PG
    LLM --> Gemini["Gemini"]
    Whisper --> WorkersAI["Workers AI"]
    Commerce --> Razorpay["Razorpay"]
```

Contracts supplies the typed wire schemas. Platform supplies shared transport, telemetry, schema gating and operator PKI tooling. Production Inference has no database access. Core imports Commerce implementation code only through the explicit `bootstrap` and `coordination` packages.

See [developer onboarding](../docs/ONBOARDING.md) for a guided code tour and [the glossary](../docs/GLOSSARY.md) for learning, billing and security terms.

## Domain vocabulary

To eliminate confusion between Obsidian personal knowledge management (PKM) and spaced-repetition software (SRS/Anki), Reka enforces a clear conceptual hierarchy:

| Domain name | Storage / algorithm name | Role |
| :--- | :--- | :--- |
| **`Vault`** | `vaults` | The learner's knowledge repository directory (e.g. an Obsidian vault). |
| **`Note`** | `Note` / `notes` | The source text document (`Physics/Entropy.md` or `.txt`) with title, path, and lifecycle. |
| **`NoteRevision`** | `NoteRevision` | Immutable historical snapshot of a note's text, semantic hash, and MinHash fingerprints. |
| **`Concept`** | `Concept` / `concepts` | Atomic, speakable unit of knowledge (<= 150 words) extracted from a note revision. |
| **`MemorySchedule`** | `ConceptSchedule` | FSRS cognitive parameters: stability ($S$), difficulty ($D$), reps, lapses, and next due date. |
| **`Question`** | `Question` / `questions` | Oral retrieval question synthesized to test a concept with a weighted rubric. |
| **`OralAttempt`** | `Attempt` / `attempts` | A learner's live spoken review attempt (`recording` $\to$ `transcribing` $\to$ `evaluating` $\to$ `evaluated`). |
| **`AudioTake`** | `AttemptTake` | 16kHz WAV recording file submitted during an attempt. |
| **`Evaluation`** | `Evaluation` | Deterministic rubric evidence matching, contradiction checks, and FSRS rating (1 to 4). |
| **`ReviewLog`** | `review_log` | Immutable audit ledger recording every spaced repetition for FSRS replay. |

## Core packages

| Path | Responsibility |
| --- | --- |
| `cmd/server/` | Runtime entry point and explicit database, identity and vault operator commands. |
| `internal/app/` | Configuration, dependency wiring, HTTPS listener, startup checks, readiness and shutdown. |
| `internal/domain/` | Domain models, FSRS scheduling, deterministic evaluation and note reconciliation algorithms. |
| `internal/httpapi/` | Public routes, authentication, tenant access checks, browser sessions, CSRF and bounded input handling. |
| `internal/service/` | Domain workflows, transactional orchestration and a thin Commerce RPC facade. |
| `internal/worker/` | Extraction, question generation and evaluation job handlers; commits require a live claim token. |
| `internal/jobs/` | Durable queue, model/tariff/task-version snapshots, fenced leases, retries, priority pools and draining. |
| `internal/store/` | PostgreSQL repositories, transactions, explicit migrations and schema checks. |
| `internal/speech/` | Bounded audio decoding, FFmpeg fallback, resampling, VAD, transcription RPC client and transcript analysis. |
| `internal/llm/` | Typed learning task port, RPC adapter, invocation context and conversion into Core domain inputs. |
| `internal/tlsconfig/` | Operator-managed HTTPS certificate loading, SPKI fingerprints and telemetry socket address parsing. |

Prompt templates, response validation and repair loops live in `reka-inference/internal/tasks/`. Core's `internal/llm/tasks/` converts typed learning results into domain values. Razorpay integration and commercial reconciliation live in Commerce.

## Storage and concurrency

Core uses a PostgreSQL connection pool shared by read and write executors. Repositories bind parameters for pooled and transactional operations. Every repository participating in a transaction must use the active transaction handle.

Vault row locks serialize conflicting mutations across processes. In-process vault mutexes supplement database coordination. Durable jobs use claim tokens and lease expiry checks so an old worker cannot commit after another worker takes its lease. External provider calls run outside short domain transactions.

```go
err := st.WriteTx(ctx, func(tx store.TxStore) error {
    if err := tx.Vaults().LockVault(ctx, note.VaultID); err != nil {
        return err
    }
    return tx.Notes().UpsertNote(ctx, note)
})
```

Operators run `reka-server db migrate`, `reka-commerce db migrate`, then `reka-commerce db activate`. Runtime startup checks activation and schema compatibility without applying DDL. Core and Commerce own separate tables in the shared database. The `coordination` package transfers an audio hold to the evaluation job inside the same transaction as the domain/job write.

## Main workflows

### Note sync

1. The client submits a manifest and changed note content through the vault sync routes.
2. Core authorizes the vault and commits the revision with an `extract_note` job.
3. The worker sends typed note inputs, the persisted task version and accounting identity to Inference.
4. Inference builds the prompt, validates the response and performs any repair calls.
5. Core reconciles concepts with existing knowledge, preserves scheduling history, and commits under the job's live claim token. Question generation uses the same task boundary.

### Spoken practice

1. Core selects a practice question and creates an owned attempt.
2. The audio route authorizes the attempt and applies billing and resource admission before processing.
3. Core decodes and conditions audio, runs VAD, and calls the hosted Whisper gateway over mTLS.
4. Core commits the transcript and an `evaluate_attempt` job, then returns `202` with processing status. Raw audio is discarded after transcription.
5. Inference judges the transcript against the rubric. Core applies deterministic evidence and grading policy, updates FSRS and records the evaluation in a fenced transaction.
6. Status requests combine local notifications with shared-database rechecks, so completion remains visible across Core replicas.

### Billing and webhooks

Core owns the authenticated billing API and browser portal, including sessions and CSRF checks. Typed Commerce RPCs perform payment and accounting operations. Core forwards bounded webhook body bytes and the signature without JSON decoding; Commerce verifies the signature before parsing. Core receives no Razorpay secret or checkpoint encryption key.

## Networking and lifecycle

Core serves a configured HTTPS origin, with `HTTPS_ADDR` defaulting to `:8443` and certificates supplied through `TLS_CERT_FILE` and `TLS_KEY_FILE`. Clients use the configured public origin. Internal LLM, Whisper and Commerce connections use mTLS gRPC targets and explicit service roles. Telemetry retains its protected Unix socket.

Readiness checks the database and required RPC dependencies using the production connections. Draining withdraws readiness, stops new job acquisition and allows active work to finish within the shutdown deadline. Transport timeout, keepalive and deployment grace-period settings are documented in the [workspace architecture](../reka-deploy/docs/ARCHITECTURE.md).

## Development checks

Run `./scripts/test-postgres.sh` from the workspace root to execute all module tests, architecture checks, vet and deployment tests against isolated PostgreSQL. `make race` runs the race suite when the test database environment is configured; `./scripts/test-postgres.sh make race` supplies that environment. Tests do not require paid provider calls.

Use transaction-scoped repositories for atomic writes. Keep learning prompts and repairs in Inference, commercial workflows in Commerce, and deterministic scheduling and grading in Core.
