# Configuration

Production settings live in `deploy/helm/reka/values.yaml`, validated by
`values.schema.json` and chart regression tests. Supply credentials through a
separate private values file based on `deploy/secrets.example.yaml`.
Local real-provider settings are illustrated in `.env.example`; `make dev`
constructs local PostgreSQL and a fake Whisper provider. Language tasks use a ChatGPT connection.

## Core

| Setting | Purpose |
|---|---|
| `CORE_ROLE` | `api`, `worker`, or `all` (`reka-core serve`) |
| `CHATGPT_CREDENTIAL_KEY` | Required base64 of 32 random bytes; same persistent key on API/worker replicas |
| `DOWNLOAD_DIRECTORY` | Optional read-only release directory; chart mounts `core.downloadsClaim` at `/downloads` |
| `DATABASE_URL` / `PGSSLROOTCERT` | PostgreSQL connection; verify-full TLS in production |
| `CORE_DB_MAX_CONNS` | Query pool size; chart accounts for notification listeners and surge replicas |
| `INFERENCE_RPC_TARGET` | Private Inference host:port |
| `ADMISSION_LISTEN` | Core API's private admission listener; default `:9093` |
| `HTTPS_ADDR`, `PUBLIC_BASE_URL` | HTTPS listener and public HTTPS origin |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | Public API origin certificate/key |
| `TRUSTED_PROXY_CIDRS` | Explicit proxies allowed to supply forwarded addresses |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` | Browser OAuth registration |
| `NATIVE_CLIENTS` | Exact native client/redirect bindings; retain `obsidian://reka/auth` |
| `WORKER_INTERACTIVE`, `WORKER_BACKGROUND`, `WORKER_MAINTENANCE` | Bounded queue execution pools |
| `AUDIO_MAX_BYTES`, `AUDIO_CONCURRENCY`, `AUDIO_PER_TENANT` | Upload byte/capacity limits |
| `WORKERS_AI_ACCOUNTS_FILE` | API's non-secret pool projection, used for durable shared admission |

Core owns `BILLING_MODE` (`off`, `shadow`, `enforced`), immutable
`BILLING_RATES_JSON`, `BILLING_MAX_CALL_NEURONS`, per-task
`BILLING_TASK_NEURON_CEILINGS`, top-up bounds and `BILLING_CHECKPOINT_KEY`.
Razorpay keys/environment/webhook secret belong only to Core. See [Billing](BILLING.md).
Disabling/changing billing does not relabel queued task/tariff snapshots.

## Inference

`CORE_RPC_TARGET` selects Core's private admission service. `RPC_LISTEN` defaults
to `:9091`. `WORKERS_AI_ACCOUNTS_FILE` includes provider tokens here, unlike Core's
projection. Account names, IDs, weights and optional daily neuron limits must
agree between the two files; the chart generates both from one source.

`WORKERS_AI_SPEECH_MODEL`, speech neurons/minute and speech concurrency configure
Whisper. Language task model/reasoning choices belong to each user's ChatGPT
settings in Core, as described in [ChatGPT](CHATGPT.md).
`WORKERS_AI_BASE_URL` supports the development fixture/provider testing; hosted
configuration uses the default Cloudflare API endpoint.

## Shared runtime

`RPC_CERT_FILE`, `RPC_KEY_FILE`, `RPC_CA_FILE` identify each process for private
mTLS. `PROBE_ADDR` defaults to `:8081`; use different loopback ports for local
processes. Kubernetes probes use private plain HTTP. `SERVICE_INSTANCE_ID`
labels content-free telemetry. `OTEL_EXPORTER_OTLP_ENDPOINT` enables direct OTLP;
leave empty to disable export. No Unix socket/log-file sidecar configuration remains.

`REKA_DEVELOPMENT=1` enables local fixture login only when origin/listeners and
internal targets are loopback. Inference also requires a loopback provider in
this mode. The production chart does not enable it. Do not combine development
mode with production credentials or databases.

## Kubernetes values

Configure `replicas.api/worker/inference`, `memory`, `core.databaseConnections`,
worker pools, database connection budget, hostname/tunnel, certificates, backups
and default-deny NetworkPolicies. Autoscaling is off by default; maximum replicas
and rollout surge must still fit PostgreSQL's connection budget.

Observability is `none` or `cloud`, using the official collector image and a
private OTLP endpoint. Cloud authorization is mounted only into that collector.
Backup credentials and tunnel credentials belong only to their workloads.
Set `secrets.chatGPTCredentialKey` separately from `billingCheckpointKey` and keep
both with the deployment secrets outside database backups. Workers need public
HTTPS egress for ChatGPT; the chart excludes private ranges from that rule.
Kubernetes Secrets need cluster encryption-at-rest and access control; they are
not permission to commit plaintext private values to Git.
