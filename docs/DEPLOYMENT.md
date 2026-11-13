# Deployment

Reka deploys to Kubernetes with the Helm chart in `deploy/helm/reka`. The chart
works on a single node or a multi-node cluster; replicas of each component are
spread across nodes when possible. PostgreSQL runs outside the cluster.

For the Android ChatGPT release, follow the additional [connection, key,
validation and reset gates](PERSONAL_RELEASE.md#deployment-and-gated-reset).
Existing personal data must remain until the real phone connection milestone.

## Prerequisites

- A Kubernetes cluster, 1.29 or newer. K3s works well; `deploy/host/bootstrap-host.sh`
  prepares an Ubuntu 24.04 host as a K3s server with a private PostgreSQL.
- [cert-manager](https://cert-manager.io/docs/installation/), installed in the cluster.
- A network-policy implementation (K3s includes one).
- PostgreSQL 16 reachable from the pods over TLS.
- A Cloudflare account with a locally managed Tunnel and DNS for your hostname.
- One or more Cloudflare accounts with Workers AI, each with an API token.
- A private Cloudflare R2 bucket for backups.
- A container registry.

## 1. Prepare a host (optional)

On a fresh Ubuntu 24.04 server, from the provider console, as root:

```sh
export K3S_VERSION='v1.33.4+k3s1'                  # a release you reviewed
export K3S_INSTALL_SHA256='<sha256 of https://get.k3s.io>'
sh deploy/host/bootstrap-host.sh
```

It installs K3s (Traefik and ServiceLB disabled, secrets encrypted at rest) and
PostgreSQL. PostgreSQL listens only on loopback and the private address
`10.10.0.1`, accepts the `reka` role over TLS from the pod network, and allows
100 connections. The script asks for the database password and prints the
PostgreSQL CA certificate for your secrets file.

After you confirm console access, run `deploy/host/lock-inbound.sh` to drop all
public inbound traffic, including SSH. Public traffic then arrives only through
the Cloudflare Tunnel. Never expose the Kubernetes API or PostgreSQL.

## 2. Build and publish images

```sh
REGISTRY=ghcr.io/<you> TAG=v1.0.0 docker buildx bake --push \
  --set "*.platform=linux/amd64,linux/arm64" --metadata-file dist/images.json
```

`dist/images.json` lists each image's digest. The chart accepts only
digest-pinned images (`name@sha256:...`). The release workflow in
`.github/workflows/release.yaml` does this when you publish a GitHub release.

## 3. Write your values

Keep two private files outside version control, for example in `.secrets/`
(mode `0600`):

**`.secrets/values.yaml`**: settings for this environment:

```yaml
hostname: reka.example.com
tunnelId: <tunnel UUID>
images:
  core: ghcr.io/<you>/reka-core@sha256:<digest>
  inference: ghcr.io/<you>/reka-inference@sha256:<digest>
  commerce: ghcr.io/<you>/reka-commerce@sha256:<digest>
  backup: ghcr.io/<you>/reka-backup@sha256:<digest>
billing:
  mode: off
  merchantName: Example Learning
```

**`.secrets/secrets.yaml`**: all credentials. Start from
`deploy/secrets.example.yaml`, which documents every field and how to generate
random values. Workers AI accounts are a list:

```yaml
secrets:
  workersAIAccounts:
    - name: primary
      accountId: <32 hex>
      apiToken: <token>
    - name: backup
      accountId: <32 hex>
      apiToken: <token>
      weight: 1
      dailyNeuronLimit: 0
```

Every setting is described in [Configuration](CONFIGURATION.md). The chart
validates values against `values.schema.json` and refuses invalid
combinations. For example, it rejects replica counts whose database
connections could exceed `database.maxConnections`.

## 4. Install

```sh
kubectl create namespace reka
helm install reka deploy/helm/reka -n reka \
  -f .secrets/values.yaml -f .secrets/secrets.yaml
```

Do not pass `--wait` on the first install. The backup status volume is bound
only when the first backup Job runs (see [Backups and recovery](#backups-and-recovery)),
and Helm would wait for it until it times out. Watch the rollout with `kubectl`
instead. Once the first backup has run, `--wait` works for later upgrades.

Before any workload starts, a hook Job (`reka-migrate`) applies the Core and
Commerce schemas and activates the database. During first install, the hook
resolves the database TLS hostname directly to `database.host`, so it does not
depend on a Service created later in the release. Upgrades use the same command with
`helm upgrade`. Services refuse to run against a database whose schema they do
not support.

Check the rollout:

```sh
kubectl -n reka get pods
kubectl -n reka rollout status deployment/reka-api
```

Then confirm sign-in, note sync, practice, a payment webhook and a real
transcription. Inspect errors without logging audio, transcripts, tokens or
callback URLs.

## What the chart creates

| Resource | Purpose |
|---|---|
| `reka-api`, `reka-worker`, `reka-inference`, `reka-commerce` | Deployments, each with a PodDisruptionBudget and an optional CPU autoscaler |
| `reka-tunnel` | cloudflared, routing the hostname to the api with verified TLS |
| `reka-migrate` | Pre-install and pre-upgrade schema migration and activation |
| `reka-backup`, `reka-restore-check`, `reka-watchdog`, `reka-backup-init` | Backup CronJobs (init is suspended; run it once) |
| `reka-health` | Hourly operational check that alerts to `secrets.backup.alertUrl` (see [Observability](OBSERVABILITY.md#alerts)) |
| `reka-ca` and per-service Certificates | cert-manager CA and mTLS identities, renewed automatically |
| `reka-postgres` | Service and EndpointSlice pointing at the external database |
| NetworkPolicies | Default deny, plus only the required paths |
| Secrets and ConfigMaps | Per-component; each service receives only its own credentials |

Every pod runs as a non-root user with a read-only root filesystem, no
capabilities, and the `RuntimeDefault` seccomp profile.

## Scaling

Set `replicas.<component>`, or enable `autoscaling` with
`autoscaling.maxReplicas`. A typical starting point is 2 api, 2 worker and 2
inference replicas, with 1 commerce replica. The chart counts database
connections at maximum scale, including notification listeners and one rolling-update surge pod per
component, and fails if the total exceeds `database.maxConnections`.

Several replicas on one host do not add node or database high availability. For
a multi-node cluster, run K3s with several server nodes and give PostgreSQL its
own high-availability setup.

## Backups and recovery

Backups run every 12 hours; restore checks run weekly; a watchdog runs hourly
and reports overdue operations to `secrets.backup.alertUrl` when set. Restic
encrypts dumps before uploading them to R2.

Initialize the repository once, then take a first backup and check it:

```sh
kubectl -n reka create job --from=cronjob/reka-backup-init backup-init
kubectl -n reka create job --from=cronjob/reka-backup backup-now
kubectl -n reka create job --from=cronjob/reka-restore-check restore-check-now
```

A backup is not proof of recovery until an off-host restore succeeds. To
restore into an empty database, run the backup image with `restore` and a
separate `RESTORE_DATABASE_URL`. Restoring pauses billing; reconcile payments
and unresolved calls before reopening it (see [Billing](BILLING.md)). Keep the
checkpoint key, restic password and tunnel credentials in a separate secure
store, because database backups do not contain them.

## Operations

Run operator commands inside an existing pod, which already has the database
and configuration:

```sh
kubectl -n reka exec deploy/reka-api -- reka-core token create --user you@example.com --name laptop
kubectl -n reka exec deploy/reka-commerce -- reka-commerce billing balance --user-id <id>
```

Leaf certificates renew automatically and applications reload them for new TLS
handshakes. Core retains its HTTPS key during renewal to preserve client pins.
Changing the CA requires a coordinated trust rollout and service restart.
After changing secrets, run `helm upgrade`;
pods restart because their configuration checksums change. Rotate a Workers AI
token by updating `secrets.workersAIAccounts` and upgrading. Remove a broken
account by deleting its entry; its usage history is kept.

## Costs

Workers AI bills per [neuron](https://developers.cloudflare.com/workers-ai/platform/pricing/).
Language model calls report their neurons; speech uses the configured
per-minute rate (default 47 neurons). Commerce records both, per account and per day, in
`workers_ai_usage` and `workers_ai_calls`.
