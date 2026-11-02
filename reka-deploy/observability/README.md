# OpenTelemetry: none, local or cloud

Select `observability.mode` in the release configuration:

| Mode | Host RAM floor | Deployed telemetry components |
| --- | --- | --- |
| `none` (default) | 4 GiB | None; the application deployment keeps its existing behavior |
| `local` | 8 GiB | Four Collector sidecars, a gateway, Tempo, Loki and Grafana |
| `cloud` | 4 GiB | Four Collector sidecars and a gateway forwarding to an external OTLP/HTTP service |

These are sizing floors, not capacity benchmarks. Allow application, OS,
PostgreSQL and backup headroom as well. `observability.enabled` has been replaced
by `observability.mode`; use `none` for the former `false` and `local` for `true`.

The local stack provisions service logs, distributed traces, log-to-trace links,
log-derived charts and Grafana alerts. Cloud storage, retention, dashboards,
correlation links and alerts are configured in the provider account. There is no
Prometheus or other local metrics database. Service metrics instrumentation
remains in code, but both telemetry modes set
`OTEL_METRICS_EXPORTER=none` and export only traces/logs. Queue gauges, token
charts, percentile metric dashboards and metric-based alerts are deferred with
metrics storage. The invocation ledger remains authoritative for usage/money.

In `local` and `cloud`, Core, LLM, Whisper and Commerce export OTLP over a protected per-pod Unix socket.
A native Collector sidecar tails each service's bounded JSON logs, removes
unapproved attributes/events, then forwards over verified mutual TLS to a private
Collector gateway. In `local`, the gateway sends traces to Tempo and logs to Loki.
In `cloud`, it reapplies the privacy processors and forwards traces/logs over
verified HTTPS to the provider. No note,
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

## Enable local storage in K3s

Publish/pin the Collector image, and pin Grafana/Tempo/Loki in the release's
`observability.images`. Set `observability.mode="local"` and accurately set
`host_memory_gib`. The renderer requires at least **8 GiB** for this local stack;
the 4-GiB reference VPS defaults to `none`. The four agent limits add 512 MiB and
the gateway/backends add 1.5 GiB.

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

## Enable cloud storage in K3s

Set an HTTPS OTLP/HTTP **base endpoint** on port 443 that accepts both traces and
logs. For example, merge this into the release configuration, replacing the host
and image digest:

```json
{
  "host_memory_gib": 4,
  "observability": {
    "mode": "cloud",
    "cloud": {"endpoint": "https://<provider-host>/otlp"},
    "images": {"collector": "ghcr.io/aleemkin/reka-collector@sha256:<digest>"}
  }
}
```

The Collector appends `/v1/traces` and `/v1/logs`; do not include those signal
suffixes in the base endpoint. Only the Collector image needs a digest in this
mode. No Tempo, Loki or Grafana Deployment, Service, ConfigMap, NetworkPolicy or
PVC is rendered. The four sidecars retain their 128-MiB limits and the gateway
retains its 256-MiB limit, totaling 768 MiB at one replica per application.

Create `.secrets/telemetry-cloud-authorization` as a private regular file with
permissions `0600`. Using an editor, store the complete Authorization header
**value**, for example `Basic <base64(instance-id:token)>` or the provider's
`Bearer <token>`, without an `Authorization:` prefix. Never put credentials in
the endpoint, release JSON, command arguments or source history. Grafana Cloud
supplies the OTLP endpoint, instance ID and access token in its OpenTelemetry
configuration; its Basic authentication uses the instance ID as username and the
token as password. See the [official Grafana Collector setup](https://grafana.com/docs/opentelemetry/collector/opentelemetry-collector/).

Regenerate workload PKI including the `telemetry` identity, then apply secrets
and the runtime manifest using the main [deployment runbook](../README.md).
`apply-secrets.py` uploads the credential as Secret `reka-telemetry-cloud`, key
`authorization`. Only the gateway references it, through
`OTEL_CLOUD_AUTHORIZATION`; application pods and sidecars do not receive it.
After rotating the file, apply secrets and restart `deployment/reka-telemetry`
so its environment receives the new value.

The gateway verifies the provider's TLS certificate using public certificate
authorities. Its default-deny NetworkPolicy permits DNS and public TCP 443
egress; it accepts inbound OTLP only from the four application workloads over
mTLS. Standard Kubernetes NetworkPolicy cannot restrict egress by provider
hostname, so the public HTTPS allowance is broader than that hostname. The
configured exporter still sends only to the selected endpoint. Retry time,
queues, request sizes and memory remain bounded. Provider outages may drop
telemetry without blocking application operation. Metrics remain disabled even
when the SaaS supports them.

## Change modes on an existing cluster

Render and apply the new mode, then wait for the application rollouts and, when
enabled, the gateway rollout. ConfigMap changes require restarting
`deployment/reka-telemetry` so the Collector reloads its exporter configuration.
When switching destinations, verify the new destination receives a trace and
redacted logs before retiring the previous backend.

`kubectl apply` does not delete resources omitted from the new manifest. After
switching from `local` to `cloud` or `none`, explicitly remove the old backend
workloads and their configuration:

```sh
kubectl -n reka delete deployment,service,configmap reka-tempo reka-loki reka-grafana --ignore-not-found
kubectl -n reka delete networkpolicy observability-tempo observability-loki observability-grafana --ignore-not-found
```

When switching to `none`, the application rollout removes the sidecars. Also
remove the gateway and telemetry policies after those rollouts finish:

```sh
kubectl -n reka delete deployment,service,configmap reka-telemetry --ignore-not-found
kubectl -n reka delete configmap reka-telemetry-agent --ignore-not-found
kubectl -n reka delete networkpolicy observability-telemetry telemetry-egress-core telemetry-egress-llm telemetry-egress-whisper telemetry-egress-commerce --ignore-not-found
```

These commands retain `reka-tempo-data`, `reka-loki-data` and `reka-grafana-data`
PVCs and their history. Decide separately whether to retain or delete that data;
no mode switch automatically deletes storage. Existing credentials also remain
until the operator removes them. The standalone Compose lab above always uses
local storage and is unaffected by the K3s mode setting.

## Renew telemetry certificates

Workload and gateway certificates expire after three months. Renew using the
existing CA, reapply secrets, restart services and `reka-telemetry`, and follow the
PostgreSQL reload procedure in the main runbook. Pod replacement deletes local
agent buffers; traces/logs are operational aids, not an accounting or recovery
source.

References: [Collector configuration](https://opentelemetry.io/docs/collector/configuration/),
[Loki OTLP ingestion](https://grafana.com/docs/loki/latest/send-data/otel/),
[Grafana data sources](https://grafana.com/docs/grafana/latest/datasources/),
[native sidecar lifecycle](https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/).
