# Architecture

## Components

| Component | Scales with | State | Talks to |
|---|---|---|---|
| **api** (`reka-core api`) | HTTP requests | PostgreSQL | inference (speech), commerce |
| **worker** (`reka-core worker`) | Job queue depth | PostgreSQL | inference (learning tasks), commerce |
| **inference** (`reka-inference`) | Concurrent Workers AI calls | none | commerce, Workers AI |
| **commerce** (`reka-commerce`) | Billing and admission calls | PostgreSQL | Razorpay |

Each runs as its own Kubernetes Deployment with its own replica count,
optional CPU autoscaler and a disruption budget when replicas or autoscaling
require one. Request/queue/concurrency scaling signals describe workload needs;
the bundled chart does not provision an external metrics adapter. `reka-core serve` runs api and worker in one
process for local development.

```mermaid
flowchart TB
    Client -->|HTTPS| Tunnel[Cloudflare Tunnel]
    Tunnel -->|verified TLS| API[api]
    subgraph Cluster[Private cluster network, mTLS]
        API -->|Transcribe| Inference[inference]
        Worker[worker] -->|Extract / Question / Judge| Inference
        API -->|billing| Commerce[commerce]
        Worker -->|tariffs, holds| Commerce
        Inference -->|reserve / settle| Commerce
    end
    API --> DB[(PostgreSQL)]
    Worker --> DB
    Commerce --> DB
    Inference --> WAI[Workers AI accounts]
    Commerce --> Razorpay
    API --> Google[Google sign-in]
```

## Source layout

```text
cmd/reka-core         api, worker, migrate and token commands
cmd/reka-inference    learning and speech gRPC service
cmd/reka-commerce     serve, migrate, activate and billing commands
internal/core         HTTP API, learning domain, FSRS, grading, jobs, storage
internal/inference    task prompts and validation, Workers AI client and dispatch
internal/commerce     accounting, pricing, payments, Workers AI balancer
internal/contracts    protobuf APIs and typed clients shared by services
internal/platform     mTLS transport, probes, telemetry, schema checks, account pool parsing
internal/archtest     dependency-boundary tests
internal/e2e          cross-service test with a fake Workers AI
deploy/helm/reka      Helm chart
deploy/images         backup and telemetry collector images
deploy/host           host bootstrap and firewall scripts
tools/modelbench      model evaluation on Reka's tasks
tools/devcerts        local mTLS certificates
```

Package boundaries are enforced by `internal/archtest`: inference has no
database access, core uses only commerce's shared `bootstrap`, `coordination`
and `migrations` packages, and binaries never link test helpers.

## Workflows

### Note sync and extraction

```mermaid
sequenceDiagram
    participant C as Client
    participant A as api
    participant W as worker
    participant I as inference
    participant M as commerce
    participant CF as Workers AI
    C->>A: Upload changed notes
    A->>A: Commit revision + extract_note job (one transaction)
    W->>W: Claim job (lease + claim token)
    W->>I: ExtractConcepts(note, tenant, job, tariff)
    I->>M: Reserve: pick account, hold funds
    I->>CF: Chat completion (JSON mode)
    CF-->>I: Concepts + usage (neurons)
    I->>M: Settle: record neurons, charge, store checkpoint
    I-->>W: Validated concepts
    W->>W: Reconcile with existing concepts, commit under live claim, enqueue questions
```

The worker commits only while it still holds the job's claim token, so a
worker whose lease expired cannot overwrite a newer result. Network calls run
outside database transactions. Question generation follows the same path.

### Spoken practice

1. api selects a due question and creates an attempt.
2. The audio upload reserves funds for grading, then api decodes the audio,
   runs voice-activity detection and calls inference to transcribe it.
3. api commits the transcript and an `evaluate_attempt` job.
4. worker asks inference to judge the transcript against the question's rubric.
   Core's deterministic policy turns the judge's evidence into a rating, then
   commits the evaluation, review log and FSRS schedule together.
5. The client polls the attempt status; any api replica sees the result.

See [Learning](LEARNING.md) for what each task does.

## Workers AI account balancing

Inference holds one or more Cloudflare accounts. Before every upstream call it
asks commerce to **reserve** capacity. Commerce picks, in one database
transaction:

- an account that is active, not cooling down, and under its optional daily neuron limit;
- the one with the lowest neuron use today (UTC) per unit of weight.

For billable language-model calls, the same transaction also reserves the
customer's funds. After the call, inference **settles** the attempt with the
neurons Cloudflare reported. Speech calls count toward balancing but are not
charged.

If an account answers with an authentication error, a rate limit, a capacity
error, a daily-quota error or a server error, inference reports it. Commerce
then skips that account until a cooldown ends, and the call moves to the next
account. Bad requests and model timeouts (`408`) do not move accounts. A request
whose outcome is unknown, because a pod restarted or the connection dropped
mid-call, keeps its reservation and blocks a repeat; after 10 minutes commerce
settles it as failed, so the job can retry. When no account is available, the job is deferred without using
an attempt. Timeouts and server errors were paid calls, so they use the job's
retry budget (see [Learning](LEARNING.md#reliability-and-versions)).

Because every replica of every service shares commerce's totals, the balance
holds across the whole cluster.

## Trust boundaries

- **Public:** only the api is reachable, through an outbound Cloudflare Tunnel.
  Users authenticate with Google sign-in or bearer tokens; every request is
  authorized against vault ownership.
- **Internal:** each service has a SPIFFE identity (`spiffe://reka/<role>`)
  issued by cert-manager. gRPC servers accept only the roles allowed to call
  them; a service certificate never replaces a tenant check.
- **Secrets:** Workers AI tokens exist only in inference pods. Razorpay keys and
  the checkpoint key exist only in commerce. Payment webhooks pass through api as
  raw bytes; commerce verifies the signature before parsing.
- **Network:** a default-deny NetworkPolicy allows only the paths shown above.

## Storage and concurrency

Core and commerce share one PostgreSQL database and own separate tables. Every
service refuses to start against a missing, older or newer schema; migrations
run only through the explicit `migrate` commands.

- Conflicting writes to a vault are serialized with row locks on the vault.
- Jobs are claimed with `FOR UPDATE SKIP LOCKED`, leased, and fenced by claim tokens.
- Enqueuing a job sends a PostgreSQL notification, which wakes workers in any pod.
  Workers also poll every two seconds.
- Attempt results publish their ID on `reka_attempts`; API listeners wake long
  polls, with two-second database polling as a fallback.
- Money uses integer units in a double-entry journal; see [Billing](BILLING.md).

## Lifecycle

Each service exposes `/livez` and `/readyz` on a private plain-HTTP port
(`8081`). The API also retains its HTTPS health routes. On shutdown, readiness is withdrawn first,
workers stop claiming jobs and finish running ones, and in-flight RPCs drain
before connections close.
