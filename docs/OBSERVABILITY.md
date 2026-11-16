# Observability

Set `observability.mode` to `none` or `cloud`. There is no bundled local
Grafana/Loki/Tempo/Prometheus stack and no application collector sidecar.

Applications emit structured stdout/stderr logs and send traces/metrics directly
to `OTEL_EXPORTER_OTLP_ENDPOINT`. In the chart that is the private
`http://reka-telemetry:4318` endpoint. Instrumentation has bounded queues/timeouts;
collector failure does not gate application readiness. Trace IDs correlate logs,
HTTP, jobs and RPCs. Request content, audio, transcripts and credentials are not
telemetry attributes.

Cloud mode runs one official digest-pinned Collector contrib agent per node.
It receives OTLP and tails only this namespace's Core/Inference pod logs from a
read-only `/var/log/pods` mount. The collector alone has the log-read permission
exception and cloud Authorization secret; application pods remain non-root
without host mounts. NetworkPolicy restricts OTLP ingress to application roles.
The collector needs no Kubernetes API token or cluster-wide RBAC.

`deploy/helm/reka/files/collector.json` defines parsing, privacy allowlists,
memory limits and bounded export. Span events and unapproved attributes are
removed before export. Application logs are parsed after the container log
wrapper; private diagnostic fields are discarded. File offsets use bounded
pod-local storage; collector recreation may lose a short log window. Logs are
operational evidence, not the financial audit trail stored in PostgreSQL.

Watch API errors/latency, oldest queued work, retry/dead/blocked jobs, transcription
failures, account exhaustion, unknown invocations, recovery gates and stale
backups. The existing health/backup watchdog jobs send alerts through the
configured webhook. A successful rollout must demonstrate one log, trace and
metric at the destination; traces alone do not establish log collection.

Useful commands:

```sh
kubectl -n reka logs deploy/reka-api --tail=100
kubectl -n reka logs deploy/reka-worker --tail=100
kubectl -n reka logs deploy/reka-inference --tail=100
kubectl -n reka logs daemonset/reka-telemetry --tail=100
kubectl -n reka exec deploy/reka-api -- reka-core health
```

Cloud endpoint/authentication are configured through
`observability.cloud.endpoint` and `secrets.telemetryCloudAuthorization`.
