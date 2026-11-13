# Configuration

On Kubernetes, configure Reka through Helm values. The chart translates them
into the environment variables below. When running binaries directly, set the
variables yourself (see `.env.example`).

## Helm values

`deploy/helm/reka/values.yaml` documents every value with its default, and
`values.schema.json` validates them. The main groups:

| Value | Meaning |
|---|---|
| `hostname`, `tunnelId` | Public hostname and the Cloudflare Tunnel that serves it |
| `images.*` | Digest-pinned images for core, inference, commerce, backup and cloudflared |
| `replicas.*`, `autoscaling.*` | Replicas per component; optional CPU autoscaling with per-component maximums |
| `memory.*` | Memory request and limit (MiB) per component |
| `database.*` | External PostgreSQL address, name, role and connection budget |
| `core.*` | Per-pod database connections, worker pool sizes, audio limits, trusted proxies, native OAuth clients |
| `billing.*` | Billing mode, merchant name, per-call neuron ceiling, top-up bounds, rate cards |
| `workersAI.*` | Model per task, neuron estimates, speech concurrency |
| `backup.*` | Instance ID and schedules |
| `health.schedule` | When the operational health check runs (alerts go to `secrets.backup.alertUrl`) |
| `observability.*` | `none`, `local` or `cloud` telemetry; optional metrics export and local Prometheus (see [Observability](OBSERVABILITY.md)) |
| `certManager.*` | Certificate lifetime and renewal window |
| `networkPolicies.*` | Enable default-deny policies |
| `secrets.*` | Every credential; supply from a private file (see `deploy/secrets.example.yaml`) |

## Personal ChatGPT deployment

`CHATGPT_CREDENTIAL_KEY` (Helm `secrets.chatGPTCredentialKey`) must decode from
base64 to exactly 32 bytes. Both Core roles receive it. Keep it outside PostgreSQL
and retain it for restores. Language task defaults/profile details are documented
in [Personal release](PERSONAL_RELEASE.md). `DOWNLOAD_DIRECTORY` optionally serves
only fixed public release artifacts; Helm configures a read-only mount using
`downloads.hostPath`. Payments use `billing.mode: off` in this release.

## Workers AI

### Accounts

`WORKERS_AI_ACCOUNTS_FILE` names the account pool. For local processes, point it
at `.secrets/secrets.yaml`; accounts come from `secrets.workersAIAccounts`, the
same source used by Helm. The chart mounts service-specific JSON arrays in
production, omitting API tokens from Commerce:

```json
[
  {"name": "primary", "accountId": "0123456789abcdef0123456789abcdef", "apiToken": "…", "weight": 1, "dailyNeuronLimit": 0},
  {"name": "secondary", "accountId": "fedcba9876543210fedcba9876543210", "apiToken": "…"}
]
```

| Field | Required | Meaning |
|---|---|---|
| `name` | yes | Stable label: lowercase letters, digits and hyphens. Usage is recorded under it. |
| `accountId` | yes | 32-character Cloudflare account ID. |
| `apiToken` | inference | Token with Workers AI permission on that account. Commerce receives the pool without tokens. |
| `weight` | no | Share of traffic relative to other accounts (default 1). An account with weight 2 receives about twice the neurons. |
| `dailyNeuronLimit` | no | Stop selecting the account after this many neurons in a UTC day. `0` means no limit. |

Removing an account from the list stops new calls to it; its history is kept.
In Helm, set the list as `secrets.workersAIAccounts`.

### Models and estimates

| Variable | Helm value | Default |
|---|---|---|
| `WORKERS_AI_EXTRACT_MODEL` | `workersAI.models.extract` | `@cf/qwen/qwen3.8-27b` |
| `WORKERS_AI_QUESTION_MODEL` | `workersAI.models.question` | `@cf/qwen/qwen3.8-27b` |
| `WORKERS_AI_JUDGE_MODEL` | `workersAI.models.judge` | `@cf/google/gemma-4-26b-a4b-it` |
| `WORKERS_AI_SPEECH_MODEL` | `workersAI.models.speech` | `@cf/openai/whisper-large-v3-turbo` |
| `WORKERS_AI_THINKING_OFF_MODELS` | `workersAI.thinkingOffModels` | `@cf/qwen/qwen3.8-27b` (comma-separated; `none` to keep every model's default) |
| `WORKERS_AI_ESTIMATE_NEURONS_PER_1K_TOKENS` | `workersAI.estimateNeuronsPer1kTokens` | `400` |
| `WORKERS_AI_SPEECH_NEURONS_PER_MINUTE` | `workersAI.speechNeuronsPerMinute` | `47` |
| `SPEECH_CONCURRENCY` | `workersAI.speechConcurrency` | `2` |

Only the speech model, per-minute quota rate and speech concurrency affect the
personal release. Legacy language model values are retained for compatibility
with historical tools; Core does not dispatch language gRPC calls. Whisper keeps
the existing coordinator and quota/cooldown allocation.

## Environment variables

### All services

| Variable | Meaning |
|---|---|
| `RPC_CERT_FILE`, `RPC_KEY_FILE`, `RPC_CA_FILE` | This service's mTLS certificate, key and the CA that signs peers |
| `PROBE_ADDR` | Plain-HTTP probe address for `/livez` and `/readyz` (default `:8081` on all components) |
| `SERVICE_INSTANCE_ID` | Instance label in logs and traces |
| `OTEL_SOCKET`, `LOG_PATH` | Telemetry socket and JSON log file; empty disables them |

### reka-core

| Variable | Default | Meaning |
|---|---|---|
| `CORE_ROLE` | `all` | `api`, `worker` or `all`; set by the `api`, `worker` and `serve` commands |
| `DATABASE_URL` | | PostgreSQL URL |
| `INFERENCE_RPC_TARGET`, `COMMERCE_RPC_TARGET` | | `host:port` of inference and commerce |
| `CORE_DB_MAX_CONNS` | `8` | Query connections per process, plus one notification connection per active role; Helm defaults to seven query connections |
| `HTTPS_ADDR` | `:8443` | api listen address |
| `PUBLIC_BASE_URL` | | Public HTTPS origin, e.g. `https://reka.example.com` |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | | api certificate (on Kubernetes, the service certificate) |
| `TRUSTED_PROXY_CIDRS` | | Comma-separated proxies whose forwarded client address is trusted |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` | | Google sign-in; empty disables browser sign-in |
| `NATIVE_CLIENTS` | `[]` | JSON list of native OAuth clients and their redirect URIs |
| `WORKER_INTERACTIVE`, `WORKER_BACKGROUND`, `WORKER_MAINTENANCE` | `4`, `2`, `1` | Worker pool sizes per priority |
| `AUDIO_CONCURRENCY`, `AUDIO_PER_TENANT`, `AUDIO_MAX_BYTES` | `2`, `1`, 32 MiB | Fleet-wide and per-user audio limits |
| `SERVER_ID` | random | Server process identity |

### reka-inference

| Variable | Default | Meaning |
|---|---|---|
| `RPC_LISTEN` | `:9091` | gRPC listen address |
| `COMMERCE_RPC_TARGET` | | `host:port` of commerce |
| `WORKERS_AI_ACCOUNTS_FILE` | | Account pool (above) |
| `WORKERS_AI_BASE_URL` | Cloudflare API | API root; override only for testing |
| Model and estimate variables | | See [Models and estimates](#models-and-estimates) |

### reka-commerce

| Variable | Default | Meaning |
|---|---|---|
| `RPC_LISTEN` | `:9093` | gRPC listen address |
| `DATABASE_URL` | | PostgreSQL URL |
| `COMMERCE_DB_MAX_CONNECTIONS` | `4` | Database connections per process |
| `WORKERS_AI_ACCOUNTS_FILE` | | Account pool; tokens are not needed |
| `BILLING_MODE` | `shadow` | `off`, `shadow` or `enforced` (see [Billing](BILLING.md)) |
| `BILLING_RATES_JSON` | `[]` | Rate cards: `[{"version":"…","paise_per_million_neurons":N}]` |
| `BILLING_TASK_NEURON_CEILINGS` | 20,000 each | JSON `{ "extract": 20000, "question": 20000, "judge": 20000 }`; snapshotted per job; judge sizes audio holds |
| `BILLING_MAX_CALL_NEURONS` | `20000` | Largest admissible paid call; also sizes holds for queued work |
| `BILLING_CHECKPOINT_KEY` | | Base64 of 32 bytes; encrypts stored call results. Required for `enforced`. |
| `BILLING_TOPUP_MIN_PAISE`, `BILLING_TOPUP_MAX_PAISE` | `10000`, `500000` | Top-up bounds |
| `BILLING_MERCHANT_STATUS`, `BILLING_MERCHANT_NAME` | `non_gst_registered` | Receipt details |
| `BILLING_REQUIRE_RECOVERY_GATE` | `true` | Require recovery and reconciliation gates before charging |
| `RAZORPAY_ENVIRONMENT` | `test` | `test` or `live` |
| `RAZORPAY_KEY_ID`, `RAZORPAY_KEY_SECRET`, `RAZORPAY_WEBHOOK_SECRET` | | Gateway credentials; empty disables payments |

Task ceilings must be positive and no larger than `BILLING_MAX_CALL_NEURONS`.
In Helm they are `billing.taskNeuronCeilings.{extract,question,judge}`.
Certificate files are reloaded for new TLS handshakes. CA trust changes require
a coordinated restart. Core HTTPS renewal retains the same key to preserve its
advertised SPKI pin; deliberate key rotation requires a restart and client repinning.
