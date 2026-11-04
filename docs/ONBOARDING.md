# Developer onboarding

Start here to understand how a Markdown note becomes a scheduled learning review. Reka has five Go modules in one `go.work` and a deployment directory. Run commands from the workspace root.

## 1. Get a passing local baseline

Install Go 1.26, Python 3.11+, Make, PostgreSQL server/client tools and FFmpeg. See [getting started](GETTING_STARTED.md) for portability, generated-code tools and optional container checks.

```sh
make test-fast
make postgres-test
make build
```

The test script creates and removes a disposable PostgreSQL instance. Alternatively, set `REKA_TEST_POSTGRES_DSN` to an isolated test database where the test user can create schemas. Tests use fake upstream services; paid provider credentials are unnecessary. PostgreSQL tests fail when the server is unavailable. Local socket listeners must be permitted.

For a focused change, pass the test command through the same fixture:

```sh
./scripts/test-postgres.sh go test ./reka-core/tests/integration/worker/...
./scripts/test-postgres.sh go test ./reka-commerce/...
./scripts/test-postgres.sh make race
make architecture-check
```

Runtime configuration starts at `.env.example`. Building or running tests does not initialize a production database. For a configured local service, build first, then run explicit initialization with `DATABASE_URL` set:

```sh
bin/reka-server db migrate
bin/reka-commerce db migrate
bin/reka-commerce db activate
```

[Deployment instructions](../reka-deploy/README.md) cover service certificates, RPC targets and other settings needed to start the four processes. Runtime constructors check schema versions and activation; they never migrate tables.

## 2. Know the ownership boundaries

| Module | Start reading here | Owns |
| --- | --- | --- |
| Core | [app bootstrap](../reka-core/internal/app/bootstrap.go), [router](../reka-core/internal/httpapi/router.go), [worker service](../reka-core/internal/worker/service.go) | Identity, notes, concepts, practice, grading, scheduling and durable jobs |
| Inference | [learning RPCs](../reka-inference/internal/rpcserver/learning.go), [task runners](../reka-inference/internal/tasks/tasks.go), [Gemini generation](../reka-inference/internal/provider/gemini/generation.go) | LLM prompts, validation, repair, upstream retries and speech gateway |
| Commerce | [engine](../reka-commerce/accounting/engine.go), [invocation reservation](../reka-commerce/accounting/invocation_reservations.go), [settlement](../reka-commerce/accounting/invocation_settlement.go) | Money, funding lots, holds, quotas, payments and reconciliation |
| Contracts | [learning models](../reka-contracts/learning/models.go), [protobuf schemas](../reka-contracts/rpc/v1/learning.proto), [Commerce client](../reka-contracts/commerce/client.go) | Shared transport types and typed RPC client |
| Platform | [transport](../reka-platform/transport/grpc.go), [telemetry](../reka-platform/telemetry/telemetry.go) | mTLS, service identity, health and observability |

Core and Commerce share PostgreSQL for explicitly coordinated transactions. Production Inference has no database access. Its LLM and Whisper gateways are independently deployed processes. Core's only Commerce implementation imports are `bootstrap` and `coordination`; ordinary billing uses the Contracts client. `make architecture-check` enforces these dependencies.

## 3. Follow a note into the learning system

```mermaid
sequenceDiagram
    participant Client
    participant Core
    participant DB as PostgreSQL
    participant Worker as Core worker
    participant LLM as Inference LLM
    participant Commerce
    participant Gemini
    Client->>Core: Manifest and note content
    Core->>DB: Commit note revision and extract_note job
    Worker->>DB: Claim job with lease and claim token
    Worker->>LLM: ExtractConcepts with tenant, model and task version
    LLM->>Commerce: Reserve quota and invocation funds
    Commerce->>DB: Atomic admission and unknown checkpoint
    LLM->>Gemini: Generate outside domain transaction
    Gemini-->>LLM: Concepts and measured usage
    LLM->>Commerce: Settle usage and encrypted response
    LLM-->>Worker: Validated concepts
    Worker->>DB: Lock vault, check lease/revision, reconcile, enqueue questions
```

Read [sync upload](../reka-core/internal/service/sync/upload.go), [ingestion](../reka-core/internal/worker/ingestion_worker.go), then [reconciliation](../reka-core/internal/service/reconcile/service.go). A note is a Markdown document; a concept is one testable knowledge element. A question tests a concept. The LLM prompt is the instruction used to extract, generate or judge; it is distinct from the learner's question.

Jobs snapshot their model, tariff and learning task version. Claim tokens fence domain commits: a worker that lost its lease cannot write stale results. Vault locks and revision checks protect concurrent edits. Provider requests run outside these short domain transactions.

## 4. Follow a practice answer

```mermaid
flowchart LR
    Queue[Practice queue] --> Attempt[Owned attempt]
    Attempt --> Admission[Billing and audio admission]
    Admission --> Audio[Bounded decoding and VAD]
    Audio --> Whisper[Whisper RPC / Workers AI]
    Whisper --> Transcript[Commit transcript and evaluation job]
    Transcript --> Judge[Inference semantic judge]
    Judge --> Policy[Core deterministic grading policy]
    Policy --> Commit[Atomic evaluation, review log and FSRS schedule]
    Commit --> Client[Notify waiting client]
```

Start with [practice selection](../reka-core/internal/service/practice/next.go), [audio submission](../reka-core/internal/service/attempt/audio_submission.go), [evaluation orchestration](../reka-core/internal/worker/evaluation_worker.go), and [evaluation commit](../reka-core/internal/worker/evaluation_commit.go). The LLM supplies evidence; Core's deterministic policy chooses the rating. FSRS updates a concept's memory schedule, rather than scheduling a whole note.

The evaluation transaction reloads current state, checks the job lease and entity relationships, then commits the evaluation, review log and schedule together. Provider settlement is independent: measured work must still be accounted for after its requesting worker loses ownership.

## 5. Understand the trust boundaries

```mermaid
flowchart TB
    User[Client: session or bearer token] -->|Public HTTPS| Core
    Razorpay -->|Signed webhook bytes through Core| Commerce
    subgraph Private[Private services: mTLS and certificate roles]
        Core -->|Learning RPCs| LLM
        Core -->|Audio RPCs| Whisper
        Core -->|Billing RPCs| Commerce
        LLM -->|Quota / settlement RPCs| Commerce
        Whisper -->|Speech quota RPCs| Commerce
    end
    Core --> DB[(PostgreSQL)]
    Commerce --> DB
    LLM --> Gemini
    Whisper --> WorkersAI[Workers AI]
```

Public authentication identifies a user; vault ownership authorizes their data. Internal mTLS identifies a service by its certificate role. RPC handlers additionally restrict methods to allowed roles. A service certificate does not replace tenant relationship checks. Commerce verifies Razorpay signatures on the original webhook bytes before parsing the event. See [the glossary](GLOSSARY.md) and [architecture](../reka-deploy/docs/ARCHITECTURE.md).

## 6. Make a first change

Choose one workflow above and read its tests alongside the implementation. Change a deterministic rule or a fake-provider fixture, run that package's tests, then run `make postgres-test` and `make build`. For concurrency or accounting changes, also run the race suite with PostgreSQL.

Use [the contribution guide](../CONTRIBUTING.md) for naming and file boundaries. HTTP changes belong in [the API specification](../reka-core/docs/API_SPEC.md); RPC changes require editing `.proto` sources and regenerating Go code. Never edit generated Go descriptors by hand.

## Breaking domain naming release

This refactor uses `Note`, `NoteRepo`, `Notes()`, `note_id`, `extract_note`, `QuestionText`/`question_text`, and `GenerateQuestion` throughout. Old Card/Prompt aliases, `/cards` routes and the `QuestionResponse.prompt` fallback are removed. FSRS retains `fsrs.Card` for its algorithmic memory state, and Commerce retains `RateCard` for prices.

Core migration `0004_domain_names.sql` renames existing tables/columns and extraction payload keys without deleting learning data. Migration `0005_learning_contract.sql` changes the default for new jobs to `learning-v3`. This contract uses rubric `text`, judge `points` and `feedback_spoken`; legacy aliases are removed. Migration `0006_document_content.sql` removes parsed sections and defaults new jobs to `learning-v4`, which sends original document content and uses subject-neutral prompts with strict source grounding. Historical migrations and persisted task-version snapshots remain unchanged, and Inference rejects unsupported versions before provider execution.

Deploy Core, Inference, Commerce and clients together after draining previous learning jobs and resolving unknown provider outcomes. Stop old processes before applying the migration, then migrate and activate before starting the new release. Existing `learning-v1` and `learning-v2` jobs/checkpoints are not automatically reinterpreted or replayed under the new prompt contract. There are no compatibility routes or RPC shims.

## Finding code and tests

Core keeps production packages under `internal` and complete service/API workflows under `tests/integration`. Algorithm tests and tests that must inspect private synchronization or SQL behavior stay beside their implementation. The [testing guide](TESTING.md) explains what belongs in each suite and how to add a compact scenario.

```text
reka-core/
  internal/
    domain/                  # learning rules and FSRS
    service/                 # application workflows by feature
    worker/                  # background job orchestration and fenced commits
    store/                   # repositories and schema migrations
    httpapi/                 # router, handlers and middleware
    testkit/                 # persisted learning graph builder
      fakes/                 # clocks, IDs, typed LLM and ASR test doubles
  tests/integration/
    httpapi/                 # HTTP contracts, billing and tenant boundaries
    worker/                  # extraction/reconciliation, generation, evaluation, fencing
    practice/                # selection and cooldown workflows
    auth/                    # OAuth, PKCE, tokens and identity
    sync/                    # service authorization and transactional enqueue
    vault/                   # settings and ownership

reka-commerce/
  accounting/                # Engine: balances, holds, payments, invocation settlement
  pricing/                   # pure integer pricing and numerical reference checks
  migrations/                # explicit accounting schema upgrades
  internal/money/            # checked arithmetic shared by pricing and accounting
  internal/billing/          # gateway orchestration and reconciliation
  internal/payment/razorpay/ # external gateway adapter
  quota/                     # project/model admission and usage
  speechquota/               # speech budget admission
  rpcserver/                 # authenticated transport adapters
  cmd/server/                # runtime and operator commands
```

Accounting operations share one transaction boundary, so their files stay in one package. New folders should own a dependency or behavior boundary; moving related transaction steps into mutually dependent packages makes changes harder to follow.
