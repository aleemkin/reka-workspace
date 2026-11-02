# Local OpenTelemetry and Grafana

This stack is self-contained: **OpenTelemetry Collector, Grafana, Tempo and
Loki**. It provisions service logs, distributed traces, log-to-trace links,
log-derived charts and Grafana alerts. There is no Prometheus or other metrics
database. Service metrics instrumentation remains in code, but this profile sets
`OTEL_METRICS_EXPORTER=none` and exports only traces/logs. Queue gauges, token
charts, percentile metric dashboards and metric-based alerts are deferred with
metrics storage. The invocation ledger remains authoritative for usage/money.

Core, LLM, Whisper and Commerce export OTLP over a protected per-pod Unix socket.
A native Collector sidecar tails each service's bounded JSON logs, removes
unapproved attributes/events, then forwards over verified mutual TLS to a private
Collector gateway. The gateway sends traces to Tempo and logs to Loki. No note,
audio, transcript, callback URL, credential or raw error field is exported. Trace
and span IDs remain restricted log fields, never metric labels. Avoid putting
user content in log messages themselves.

The agent maintains file offsets across container restarts within the pod; its
state is ephemeral when the pod is replaced. Queues, retry time, request sizes,
memory and log rotation are bounded. Collector/backend outages can drop telemetry
and do not block application readiness/liveness, usage persistence or practice.
Native sidecar termination leaves the Collector running while its service drains.

## Run the isolated validation

From the workspace root:

```sh
make observability-test
```

This builds the Collector, creates disposable certificates and a random Grafana
password, and starts an isolated Docker project. It checks all four agents,
cross-service trace structure, redacted logs, Grafana provisioning/links/alerts,
mutual TLS enforcement and recovery after a forced agent crash. It makes no
provider/payment requests and removes only its own containers/volumes.

## Use a local lab

Prepare private files without overwriting existing keys, then render the lab:

```sh
python3 reka-deploy/scripts/prepare-secrets.py --directory .secrets
make pki
docker build -t ghcr.io/aleemkin/reka-collector:workspace reka-deploy/observability/collector
python3 reka-deploy/observability/local.py --directory .generated/observability --pki .secrets/pki --password-file .secrets/grafana-admin-password
docker compose --env-file /dev/null -f .generated/observability/compose.json up -d
```

Open `http://127.0.0.1:3000` and sign in as `admin` using the protected password
file. This lab runs the observability infrastructure, not a second application
deployment. Agents listen on separate named-volume Unix sockets; the integration
fixture injects synthetic data through them. Production services use the K3s
configuration below. Stop the lab with `docker compose ... down`; add `--volumes`
only when intentionally deleting the lab history.

## Enable in K3s

Publish/pin the Collector image, and pin Grafana/Tempo/Loki in the release's
`observability.images`. Set `observability.enabled=true` and accurately set
`host_memory_gib`. The renderer requires at least **8 GiB** for this local stack;
the 4-GiB reference VPS defaults to observability off. This is a sizing floor, not
a capacity benchmark. The four agent limits add 512 MiB and the gateway/backends
add 1.5 GiB. Allow application, OS, PostgreSQL and backup headroom as well.

Regenerate workload PKI with the included `telemetry` identity, apply protected
secrets, render and apply the runtime manifest following the deployment runbook.
All observability services are private ClusterIP services and covered by default
deny NetworkPolicies. No Tunnel route or public port exposes Grafana, Tempo or
Loki. From an authorized administration connection, use:

```sh
kubectl -n reka port-forward --address 127.0.0.1 service/reka-grafana 3000:3000
```

The Kubernetes API remains private; establish the separately secured admin
connection first. Do not publish a Kubernetes API or bypass the host firewall.

Tempo keeps 48 hours of traces; Loki keeps seven days of logs. Local PVCs request
4 GiB, 8 GiB and 1 GiB for Tempo, Loki and Grafana. Retention is time-based and PVC
requests are not disk quotas on K3s local-path storage: monitor actual host disk
space, size the disk deliberately, and shorten retention before sustained pressure.
There is one backend replica per service, so observability is not highly available.

Grafana provisions the **Reka operations** dashboard and four log-based alerts:
accounting failures, worker panic/dead jobs, sustained service errors and telemetry
export failures. Notification destinations require an operator-configured Grafana
contact point; no outbound recipient is configured by source or tests. Backup
freshness/recovery notifications remain independently handled by the existing
watchdog. Metric-based availability/SLO/quota alerts are not represented as active.

Workload and gateway certificates expire after three months. Renew using the
existing CA, reapply secrets, restart services and `reka-telemetry`, and follow the
PostgreSQL reload procedure in the main runbook. Pod replacement deletes local
agent buffers; traces/logs are operational aids, not an accounting or recovery
source.

References: [Collector configuration](https://opentelemetry.io/docs/collector/configuration/),
[Loki OTLP ingestion](https://grafana.com/docs/loki/latest/send-data/otel/),
[Grafana data sources](https://grafana.com/docs/grafana/latest/datasources/),
[native sidecar lifecycle](https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/).
