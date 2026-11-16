# Deployment and recovery

Production uses the Helm chart in `deploy/helm/reka`, on K3s/Kubernetes with
cert-manager and NetworkPolicy support. PostgreSQL stays outside the chart.
Cloudflare Tunnel provides public access; database, probes and admission stay private.

## Release artifacts

```sh
REGISTRY=ghcr.io/<owner> TAG=<version> docker buildx bake --push \
  --set '*.platform=linux/amd64,linux/arm64' --metadata-file dist/images.json
cd obsidian_plugin
npm ci && npm run package
```

Custom images are Core, Inference and backup. The Collector uses the official
contrib image, pinned by digest in chart values. Set environment-specific image
digests from the build metadata. The plugin package contains `reka/` with
`main.js`, `manifest.json` and `styles.css`, plus a SHA-256 checksum.
The GitHub release workflow validates and publishes images and plugin artifacts.

Use separate private values files: `.secrets/values.yaml` for environment settings
and `.secrets/secrets.yaml` for credentials (see `deploy/secrets.example.yaml`).
Keep secrets out of Git and command-line literal values. Only Inference receives
Workers AI tokens; Core gets a token-free pool projection and billing/payment keys.
Core also needs `secrets.chatGPTCredentialKey`, generated separately with
`openssl rand -base64 32`. API and worker must share this persistent key. Keep it
outside the database backup with the deployment secrets. Billing defaults to
`off` for ChatGPT-funded learning.

To serve releases through Core, set `core.downloadsClaim` to an existing PVC
containing `reka-obsidian.zip`, `SHA256SUMS` and `release.json` (and an APK only
if maintaining a separate release). API mounts it read-only at `/downloads`.
Only the four named `/downloads/` routes are public; downloads bypass caches.

## Upgrade from the old three-service release

Do not deploy this as an assumed zero-downtime mixed-version upgrade. It changes
schema, the practice API and the admission owner; old APKs are unsupported.

1. Save the old chart/images and an encrypted backup. Prove forward migration
   against an isolated restore, including queued jobs and financial invariants.
2. Update private values to the new shape. Remove `images.commerce`,
   `replicas.commerce`, `memory.commerce`, `commerce.databaseConnections` and
   `autoscaling.maxReplicas.commerce`. Remove the Android OAuth client entry.
   Telemetry supports only `none`/`cloud`: remove old local-stack images,
   storage, metrics-retention and Grafana-password fields. Use the official
   collector digest, never the deleted custom launcher image.
3. Pause writes/admission, stop new worker claims and drain uploads/jobs/settlements.
   Reconcile unknown provider calls. Stop the old dispatchers before ownership moves.
4. Apply the new chart/runtime pair. The Core migration command applies both
   existing migration histories and activates schema version 5. The migrator
   handles both origin's version-3 ChatGPT database and the refactor's version-3
   pending-practice database without dropping data. Migration 5 repairs missing
   question/version links. Verify this against a restore before production cutover.
5. Verify login, publishing, pending resume/skip, private admission, learning,
   billing/quotas, telemetry and backup status; then reopen traffic. Real provider
   smoke calls cost money and should be chosen explicitly by the operator.

The user-facing question endpoint is now POST `practice/acquire`. Old start,
finish and GET-next endpoints are removed. The plugin is the supported client.
Remove the hosted APK and point download instructions to the plugin release.
Changing local code does not change files on the Azure host.

## Install and inspect

Prepare the host/database and tunnel as described by `deploy/host` scripts.
Review firewall rules before running them; retain console access. TLS must verify
PostgreSQL's private DNS name. Do not expose PostgreSQL or the Kubernetes API.

```sh
kubectl create namespace reka
helm upgrade --install reka deploy/helm/reka -n reka \
  -f .secrets/values.yaml -f .secrets/secrets.yaml
kubectl -n reka get pods,jobs,cronjobs
kubectl -n reka rollout status deployment/reka-api
kubectl -n reka rollout status deployment/reka-worker
kubectl -n reka rollout status deployment/reka-inference
```

On first install, the backup status PVC binds when the first backup job runs;
watch this explicitly instead of using Helm `--wait` before it has bound.
The migration hook creates its database secret first, then runs one
`reka-core migrate` container. Runtime startup checks schema/activation, never DDL.

API and worker use the Core identity; Inference has a separate identity.
`reka-core:9093` selects API pods for private Admission RPCs. Public Tunnel routes
only to `reka-api:8443`. Requests/limits, private probes, rolling updates, graceful
shutdown and connection budgeting are defined by the chart. Telemetry failure
must not gate application readiness. Scale replicas only within the database budget.

## Backup, restore and rollback

Keep encrypted restic backups off the VM, and store the checkpoint encryption key
separately. The backup image contains PostgreSQL tools and restore validation,
including ledger checks. The chart schedules backups, isolated restore exercises
and last-success alerts. Initial targets are a 12-hour recovery point and a
four-hour recovery time; verify them through exercises. Logical dumps do not
provide point-in-time recovery or node/database HA.

The backup helper's `restore` command requires a distinct empty recovery database
and restores with billing recovery gates paused. Review the helper's `--help` and
supply credentials through the backup Secret. Validate financial invariants and
reconcile gateway/provider outcomes before using `reka-core billing recovery-verify`
with both explicit verification flags. Restore is an operator action, never an
automatic application startup behavior.

Image rollback is safe only against a tested compatible schema/state contract.
Current runtime checks require the exact schema version. Git/Helm rollback does
not undo database writes or payments. Before traffic reopens a pre-cutover restore
may be viable; after new writes, restoring an old snapshot can lose them and
requires reconciliation. Never reset the live database to simplify deployment.
