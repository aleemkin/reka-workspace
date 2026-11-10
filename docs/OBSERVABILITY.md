# Observability

Choose `observability.mode` in Helm values. Telemetry failures must not block
learning requests or make a healthy service unready.

| Mode | Resources |
|---|---|
| `none` | No collector sidecars or telemetry stack; application logs remain available |
| `local` | Collector sidecars/gateway, Grafana, Tempo, Loki, optional Prometheus, provisioning and dashboards |
| `cloud` | Collector sidecars/gateway forwarding to a configured HTTPS OTLP endpoint |

Pin every enabled observability image by digest. Local mode requires a Grafana
admin password; cloud mode requires the OTLP endpoint and authorization value.
Credentials live in the private secrets file. Grafana and collectors are internal
services, not public ingress routes.

## Data flow

Applications write bounded traces to a Unix socket and structured logs to a
shared pod volume. A collector sidecar forwards them to an authenticated gateway.
In local mode the gateway sends traces to Tempo, logs to Loki, and metrics to
Prometheus's internal OTLP/HTTP receiver. In cloud mode
it forwards scrubbed telemetry to the configured provider. Sidecar state is
bounded and ephemeral; backend storage is configured through
`observability.storage`.

Logs and spans describe operations, outcomes, durations, and service instances.
They must not include source notes, prompts, audio, transcripts, tokens, payment
signatures, callback URLs, or raw provider error bodies. Provider failures expose
status/category rather than upstream messages that may echo private content.

Application metric instruments include operation latency, queue demand,
billing-blocked work, provider usage, and pool pressure. Metrics are enabled by
default when observability is active; `observability.mode=none` creates no stack.
Set `observability.metrics.enabled=false` to retain traces and logs without
metrics export, Prometheus storage, or the Grafana metrics dashboard.

Local metrics use a digest-pinned Prometheus 3.13.5 image, a 4 GiB PVC, and
retention bounded by both 15 days and 3 GB. Configure
`observability.images.prometheus`, `observability.storage.prometheus`,
`observability.metrics.retention`, and `observability.metrics.retentionSize` as
needed. Leave room on the volume for the WAL and storage overhead. Cloud mode
uses the existing OTLP endpoint and authorization and provisions no Prometheus.

The **Reka metrics** Grafana dashboard shows operation p95 latency, runnable job
depth/age, operation errors, connections in use, and provider neurons. Metrics
pass through the sidecar's attribute allowlist before leaving the pod; resource
labels retain service identity without learner content or tenant identifiers.
Money and billable usage remain authoritative in the accounting ledger.

For example, inspect queue pressure with
`max by (priority) (reka_queue_depth)` and operation latency with
`histogram_quantile(0.95, sum by (le, service_name, operation) (rate(reka_operation_duration_seconds_bucket[5m])))`.
The chart's optional HPA still uses Kubernetes CPU metrics. Queue-based
autoscaling requires a separately configured metrics adapter and scaling policy.

## Health and operations

All four components expose plain HTTP `/livez` and `/readyz` on the internal
`PROBE_ADDR` (default `:8081`). API's HTTPS routes also retain their existing
health endpoints. Kubernetes uses the internal listener. Readiness checks the
database and required internal services; liveness does not depend on a model
provider or telemetry backend.

On shutdown Core withdraws readiness, stops claiming jobs, drains in-flight
work, cancels listeners, then closes database/RPC clients. Notification listeners
reconnect after database interruptions; fallback polling recovers missed events.

Inspect `kubectl logs` for the relevant component and collector when diagnosing
an outage. Check database connection budgets and billing/account cooldowns before
increasing replicas. Queue gauges represent shared database state: use a maximum
across replicas rather than summing duplicate observations. Verify off-host
restores regularly.

## Alerts

The Grafana alert rules exist only in `local` mode. In every mode, the
`reka-health` CronJob (`reka-core health`, hourly by default, `health.schedule`)
checks the database and alerts when:

| Check | Condition |
|---|---|
| `workers_ai_failures` | Half or more of at least 10 Workers AI calls failed in the last hour |
| `workers_ai_unresolved` | A call has had no outcome for over 20 minutes (commerce expires them after 10) |
| `workers_ai_no_capacity` | Every account is cooling down |
| `jobs_dead` | A job failed permanently in the last hour |
| `jobs_blocked` | A job has been blocked for over an hour (other than a customer's missing funds) |
| `queue_stalled` | Learning jobs have been due for over an hour while capacity is available |

Findings are logged and posted as JSON to `secrets.backup.alertUrl` (HTTPS),
which also receives backup watchdog alerts. The body has `text` and `content`
fields, so Slack and Discord incoming webhooks display it directly. Without a
URL, the job only fails and logs its findings.
