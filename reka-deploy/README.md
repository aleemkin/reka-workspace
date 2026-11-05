# Standalone K3s deployment

The base deployment targets a Linux VPS with approximately two vCPUs and
4 GiB RAM. `observability.mode` defaults to `none`; `cloud` also supports the
4-GiB host, while `local` requires at least 8 GiB.
The bootstrap supports Ubuntu 24.04 on AMD64 or ARM64. It uses one node with ordinary always-on PostgreSQL on that host.
Application services are separate pods; no local Whisper model is installed.
All Kubernetes Services are private. Public traffic arrives only through an
outbound Cloudflare Tunnel, with verified TLS to Core.

Local test results and the required post-provisioning checks are recorded in
[validation](docs/VALIDATION.md).

This is a single failure domain. Replicating pods on one VPS does not provide
node or database high availability or add CPU/RAM. Increase the machine size
before sustained memory/CPU pressure; benchmark before enabling HPA.

## Prepare locally

From `reka-workspace/`:

```sh
python3 reka-deploy/scripts/prepare-secrets.py --directory .secrets
make pki
cp reka-deploy/release.example.json .secrets/release.json
```

Keep `.secrets/` private and outside source history. Edit its JSON files with an
editor; do not put tokens in command arguments or chat. Set:

- `release.json`: Cloudflare account ID, locally managed tunnel UUID, Gemini
  project/model IDs, merchant name when accepting payments, and actual image digests.
- `grafana-admin-password`: generated private Grafana administrator password for
  `observability.mode="local"`.
- `telemetry-cloud-authorization`: for `observability.mode="cloud"`, a private
  `0600` file containing the provider's complete Authorization header value
  (for example, `Basic <base64(instance-id:token)>`). Follow the
  [cloud telemetry setup](observability/README.md#enable-cloud-storage-in-k3s);
  keep the credential out of release JSON.
- `workers-ai-token`: an account-scoped token with Workers AI run permission.
- `llm.json`: Gemini key(s) for the configured project.
- `core.json`: Google OAuth client and exact callback
  `https://reka.aleemk.in/api/v1/auth/google/callback`. Include `NATIVE_CLIENTS` as a JSON string registering
  `android` → `in.aleemk.reka://oauth/callback` and `obsidian` → `obsidian://reka/auth`.
  Restart Core after updating this Secret; the registry is loaded at startup.
- `commerce.json`: Razorpay credentials and immutable published rate cards before paid rollout. Never protect the webhook route with interactive Cloudflare challenges or Access authentication. Its
  checkpoint key is generated locally and must survive recovery.
- `r2-backup.json`: private bucket-scoped R2 S3 credentials, encrypted repository
  password, and `s3:https://<ACCOUNT_ID>.r2.cloudflarestorage.com/<BUCKET>/reka`.
  Use region `auto`; keep the bucket private.
- `tunnel-credentials.json`: credentials for a **locally managed** named tunnel,
  obtained through Cloudflare's documented tunnel creation flow. This is distinct
  from a remotely managed tunnel token. Configure the DNS CNAME for
  `reka.aleemk.in` to `<TUNNEL_UUID>.cfargotunnel.com`.

The PKI command creates distinct SPIFFE workload identities and a private CA.
Only each service's own key is mounted into its pod. Origin TLS is verified using
that CA. Public clients trust Cloudflare's public WebPKI certificate; never give
them Core's internal SPKI pin. No `noTLSVerify` option is enabled.
cloudflared uses fatal-only local logs to avoid logging callback URLs on failed
origin requests. Use its readiness/metrics for availability, and restrict remote
Cloudflare log streaming; do not enable request/header debug logs.

Build images locally:

```sh
python3 reka-deploy/scripts/build-images.py --tag workspace
```

Publishing is explicit (`--push`) and requires your registry login. Copy the
returned immutable application coordinates into `release.json` and the Collector
coordinate into `observability.images.collector` for `local` or `cloud`.
Independently pin cloudflared by digest. `local` additionally requires pinned
Grafana, Tempo and Loki images. No deployment accepts mutable tags.

The included `.github/workflows/ci.yaml` and release workflow operate after this
workspace becomes the repository root. During staging, run the Make targets and stack test locally;
the original root CI is unchanged.

## Prepare the new VPS

Provision the VPS yourself; bootstrap does not purchase cloud resources. Use a
fresh Ubuntu 24.04 AMD64 or ARM64 host. Confirm provider-console access before closing SSH.
Transfer the reviewed deployment directory and `.secrets/` securely, preserving
0700 directories and 0600 files. Never expose a Kubernetes API or PostgreSQL port.

Select a supported K3s release and review/checksum its official installation
script. In the provider console, run as root:

```sh
export REKA_SECRETS_DIR=/root/reka-secrets
export K3S_VERSION='REPLACE_WITH_REVIEWED_K3S_RELEASE'
export K3S_INSTALL_SHA256='REPLACE_WITH_REVIEWED_INSTALL_SCRIPT_SHA256'
sh reka-deploy/scripts/bootstrap-host.sh
```

The bootstrap disables Traefik and ServiceLB, encrypts Kubernetes secrets at rest,
limits container logs, creates private node address `10.10.0.1`, and enables
systemd PostgreSQL with SCRAM and TLS. PostgreSQL listens on loopback and the
private address only, with 60 connections and 128 MiB shared buffers. IPv6-capable
hosts get dual-stack pods and IPv6 masquerading. Test connectivity from actual
pods to Workers AI, Gemini, R2 and the container registry; a Tunnel does **not**
provide general outbound IPv4/NAT64 for an IPv6-only host.

Set `KUBECONFIG=/etc/rancher/k3s/k3s.yaml` and use the installed `kubectl`:

```sh
kubectl create namespace reka
python3 reka-deploy/scripts/apply-secrets.py --directory /root/reka-secrets
python3 reka-deploy/k3s/render.py --release /root/reka-secrets/release.json --phase initialize > /root/reka-initialize.json
kubectl apply -f /root/reka-initialize.json
kubectl -n reka wait --for=condition=complete job/reka-db-init --timeout=300s
python3 reka-deploy/k3s/render.py --release /root/reka-secrets/release.json > /root/reka-runtime.json
kubectl apply -f /root/reka-runtime.json
kubectl -n reka rollout status deployment/reka-commerce --timeout=180s
kubectl -n reka rollout status deployment/reka-core --timeout=180s
kubectl -n reka rollout status deployment/reka-cloudflared --timeout=180s
```

The initialization Job runs Core migrations, Commerce migrations, and schema-checked activation in sequence. This release targets a fresh PostgreSQL database. Runtime services refuse absent or incompatible schemas.

Initialize the R2 Restic repository once using the backup job template; run
`backup` and `restore-check` immediately after initialization. The
[job helper](scripts/backup-job.py) creates those jobs without exposing secrets:

```sh
python3 reka-deploy/scripts/backup-job.py init
python3 reka-deploy/scripts/backup-job.py backup
python3 reka-deploy/scripts/backup-job.py restore-check
```

Confirm HTTPS login, native PKCE, note ingestion, practice, webhook routing, and a
real Workers AI transcription. Check `kubectl -n reka get pods` and inspect errors
without logging audio, transcripts, bearer tokens, callbacks, or secrets. The new
transcription path explicitly reports when word alignment is unavailable.

After confirming console recovery access, install `lock-inbound.sh` and configure
a Hetzner stateful firewall with **no public inbound allow rules**. The host policy
preserves K3s networking and IPv6 control traffic while denying new public TCP/UDP
connections, including SSH. Manage the node via the provider console or a
separately secured private administrative channel. No NodePort, LoadBalancer,
public reverse-proxy listener or exposed sidecar port is provisioned.

## Scaling and operation

Each component scales independently, for example:

```sh
kubectl -n reka scale deployment/reka-llm --replicas=2
```

Headless gRPC Services and client round-robin distribute calls over available
pods. Quotas/funds stay database-coordinated; audio admission remains **two
fleet-wide, one per tenant** regardless of replica count. Defaults use eight Core
and four Commerce database connections per pod. The renderer budgets maximum
replicas plus rolling-update surge and reserves twenty administrative connections.
LLM and Whisper have zero application database connections.

`cloudflare_daily_audio_minutes` defaults to **60 admitted audio minutes per UTC
day for the entire Cloudflare account**, shared by every Whisper replica. Commerce
reserves this allowance before each Workers AI dispatch and records the outcome
without storing audio/transcripts. Interrupted or uncertain calls retain their
conservative allowance until the daily reset and cannot silently repeat an ID.
Definite failures also retain provider allowance conservatively. This is a
configurable usage bound, not a currency-price guarantee; speech still produces
no separate customer charge. Exhaustion returns `429` with retry guidance.

CPU HPA manifests are optional and disabled initially. The renderer also requires
`scaling_validation_passed=true` before accepting `autoscaling_enabled=true`. Do not activate them until
two-replica load/failure tests show a useful improvement within provider quotas,
audio admission and node resources. Do not scale individual components to zero.

Choose the [OpenTelemetry mode](observability/README.md) in the release JSON and
declare accurate `host_memory_gib`:

- `none` (default): the existing 4-GiB deployment without telemetry components.
- `local`: at least 8 GiB, with Collector sidecars/gateway, local Tempo, Loki and
  Grafana, provisioned dashboards, correlation links and log-based alerts. Pin
  all four observability images.
- `cloud`: at least 4 GiB, with Collector sidecars/gateway forwarding PII-scrubbed
  traces/logs to an external HTTPS OTLP/HTTP endpoint. Pin only the Collector
  image, set `observability.cloud.endpoint`, and apply the protected cloud
  authorization file. Local Tempo, Loki and Grafana resources are omitted;
  retention, dashboards and alerts belong to the provider account.

Replace the former `observability.enabled=false/true` with `mode="none"/"local"`.
Metrics export/storage remains deferred in both telemetry modes. When changing
an existing deployment, follow the [mode-switch cleanup](observability/README.md#change-modes-on-an-existing-cluster):
`kubectl apply` alone leaves omitted backend workloads running. Storage deletion
remains an explicit operator decision.

Kubernetes log rotation is bounded. An hourly watchdog fails overdue backup/recovery checks and can notify a protected
HTTPS destination from `.secrets/backup-alert-url`. External uptime checks and
that notification route must be configured before paid launch.

Renew workload certificates **before their three-month expiry** using
`go run ./reka-platform/cmd/pki --out .secrets/pki --renew`, apply secrets, and roll
the four application deployments and `reka-telemetry` in `local` or `cloud`. Install the renewed PostgreSQL certificate/key on the node
and reload PostgreSQL as well. Preserve the CA, repository password, checkpoint
key, gateway credentials and release manifests in your separate secret recovery
process; database snapshots do not replace those secrets.

## Backups and recovery

Backups run every 12 hours; isolated restores run weekly. Retention is fourteen
days plus eight weekly snapshots. Restic encrypts before uploading to R2. Temporary
dump space is bounded to 4 GiB; increase it deliberately as the database grows.
The backup container uses PostgreSQL 16 tools to match Ubuntu 24.04's default
server major. If changing server major, rebuild matching backup/restore tooling
and validate recovery before upgrading.

The hourly watchdog checks backup age and weekly restore age; add a private
`backup-alert-url` file before applying secrets to enable external notification.
Monitor `backup.json` and `restore-check.json` on `reka-backup-status`; an overdue
successful backup (>18 hours) requires an alert. A backup is not evidence of
recovery until an off-host exercise actually restores it within four hours.

Restore into an empty PostgreSQL database using `backup.py restore` with a
separate protected `RESTORE_DATABASE_URL`. Restoration atomically pauses both
billing gates. Start the restored service in shadow mode, reconcile gateway
captures/refunds and unresolved calls, then explicitly reopen charging. Never
reconstruct missing usage as estimated customer charges. See
[commercial operations](../reka-core/docs/COMMERCIAL_OPERATIONS.md).

See [CPU/host portability](docs/PORTABILITY.md) for ARM64 and Oracle A1 hosting.
Oracle resource creation and account upgrades are not part of this bootstrap.

## Cost assumptions

The historical CX22 €3.79 estimate is not a verified current all-in quote.
Hetzner's published June 2026 adjustment lists CX23 at €5.49/month excluding IPv4
and VAT in Germany/Finland; availability and the actual checkout govern your
purchase. Workers AI lists `large-v3-turbo` at $0.000513 per audio minute at the time
of this implementation. R2 storage/operations, Gemini usage, applicable taxes,
registry costs and your card issuer's exchange rate/fees are separate. A Visa
Classic card name does not determine the final INR amount or guarantee acceptance.

Sources: [Hetzner pricing](https://docs.hetzner.com/general/infrastructure-and-availability/price-adjustment/),
[Workers AI model/API](https://developers.cloudflare.com/workers-ai/models/whisper-large-v3-turbo/),
[Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/),
[R2 S3 compatibility](https://developers.cloudflare.com/r2/api/s3/api/),
[Restic S3 setup](https://restic.readthedocs.io/en/stable/030_preparing_a_new_repo.html#s3-compatible-storage).
