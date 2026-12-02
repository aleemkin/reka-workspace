# Reka operations guide

## 1. Production Deployment with Helm

The Helm chart in `deploy/helm/reka` packages Reka for Kubernetes / k3s:

### 1.1 Values and credentials

Use digest-pinned images from your container registry (for example `ghcr.io/aleemkin/reka-*` published by `.github/workflows/release.yaml`) for `images.api`, `images.learning`, `images.transcribe`, and `images.tts`, alongside the pinned `images.postgres` and `images.couchdb` digests. If the registry packages are private, configure `imagePullSecrets`. Set `recordings.endpoint` to the R2 S3 origin and `recordings.bucket` to the private application bucket. Supply bucket-scoped writer and reader credentials through the corresponding `secrets.recordings` entries. Keep the restic backup bucket separate.

Set lifecycle expiry for the `answers/` prefix to at least one day. The upload window is five minutes and transcription has a 30-minute processing budget. Set the bucket CORS policy to allow the origins used by your Obsidian builds, the PUT method, and `If-None-Match`. Test the signed URL and CORS policy with the deployed client. [R2 CORS documentation](https://developers.cloudflare.com/r2/buckets/cors/)

Ingestion and transcription start with one replica and use `Recreate` to avoid overlap. Add per-vault feed ownership and cross-replica provider budgets before scaling those workloads. The learning and API replica limits are configurable separately.

### 1.2 Install or upgrade

```bash
helm upgrade --install reka deploy/helm/reka \
  --namespace reka --create-namespace \
  -f my-production-values.yaml
```

Set `nodeName` to the K3s node hosting the stateful database volumes (default `reka`). `reka-postgres` and `reka-couchdb` pin to that node via `local-path` storage; stateless workloads (`api`, `learning`, `ingest`, `transcribe`, `tts`, `tunnel`, `migrate`, `health`, `telemetry`) can schedule on any node in the cluster (`tts` still selects `amd64`). Use the direct migration procedure below when replacing a host-PostgreSQL / private-TLS deployment.

Complete the host backup setup in section 3 after each install or upgrade. Helm supplies the backup credentials but does not install or enable the host timer.

### 1.3 End-to-end smoke test

Run this against the local backend:

```bash
python3 tests/smoke/workflow.py
```

For an installed staging chart, supply `REKA_SMOKE_TOKEN` for a test account with a configured AI provider, pass `--url` for the deployment, and pass `--recording` with a short spoken WAV about the fixture note. To exercise restart recovery, stop transcription before submission, run with `--pause-after-confirm`, and start transcription before resuming. The test uses a new vault and checks replication, duplicate confirmation, and one FSRS review.

---

## 2. Host Bootstrap & Infrastructure Hardening

Reka runs on Ubuntu 24.04 using `deploy/host/bootstrap-host.sh`. Run bootstrap from the host console (or set `REKA_ALLOW_SSH=1` to keep port 22 open): by default it installs a strict inbound-deny firewall. Supply the reviewed `K3S_VERSION` and installer checksum, and set `REKA_NODE_NAME` if the node should have a name other than `reka`.

1. Verifies WireGuard kernel support, persists module loading, and installs K3s with `flannel-backend: wireguard-native`, Traefik and ServiceLB disabled, secrets encryption, and resource reservations. Bootstrap fails if the node or WireGuard interface does not become ready.
2. Installs the `nftables` host firewall (`reka-inbound.service`) before starting K3s. K3s depends on that firewall at boot (`Requires=reka-inbound.service`). Unsolicited public inbound traffic is denied; if expanding to multiple VPSes, pass `REKA_PEER_IPS` on each node to allow UDP `51820`/`51821` (WireGuard) and TCP `6443`/`10250` (K3s) strictly between cluster nodes, and set `REKA_K3S_URL` + `REKA_K3S_TOKEN` on worker nodes.
3. PostgreSQL 16 runs inside Kubernetes as `StatefulSet/reka-postgres` (`local-path` PVC, `ssl=off`, SCRAM-SHA-256 auth) alongside `StatefulSet/reka-couchdb`. Helm clients connect to `reka-postgres.<namespace>.svc.cluster.local:5432` with `sslmode=disable`; NetworkPolicies restrict port `5432` strictly to authorized Reka pods and deny database egress.

Public traffic follows HTTPS → Cloudflare Tunnel → private HTTP API on port 8080. Retain Cloudflare's public TLS settings and normal certificate verification for R2, Google, AI providers, telemetry, and restic. K3s also retains its own control-plane certificates.

WireGuard encrypts cross-node **pod** traffic automatically (including stateless pods connecting to `reka-postgres` and `reka-couchdb` across VPS nodes). See [K3s networking](https://docs.k3s.io/networking/basic-network-options) and [port requirements](https://docs.k3s.io/installation/requirements).

### 2.1 Direct migration from host PostgreSQL / private TLS

Perform one cold cutover using matching application images, chart, and plugin build.

1. Take a coordinated backup of any data to retain (`pg_dump -Fc --no-owner --no-acl reka > pre-cutover.dump`). Save the existing values and K3s config. Record the existing K3s node name and set both `REKA_NODE_NAME` and Helm `nodeName` to it; do not rename a node with existing local volumes.
2. Stop application writers and suspend the Reka CronJobs (such as health/backup/watchdog). Stop the coordinated-backup timer and wait for running jobs/backups to finish. Stop tunnel traffic during the cutover.
3. Update deployment values: remove `certManager`, `secrets.databaseCA`, `networkPolicies.podCIDR`, `database.host`, and `core.downloadsClaim`, and add `images.postgres` and `database.storage` (plus `imagePullSecrets` if using a private registry). Run `deploy/host/bootstrap-host.sh` with the matching `REKA_NODE_NAME` (and `REKA_ALLOW_SSH=1` if administering over SSH). It switches K3s to WireGuard and updates the host firewall without deleting local volumes.
4. Check `k3s kubectl get nodes -o wide`, `ip link show flannel-wg`, `wg show`, and `nft list table inet reka_inbound`. On dual-stack hosts, check `flannel-wg-v6` too.
5. Install/upgrade the new Helm chart with matching `nodeName`. Wait for `reka-postgres-0` to become Ready, restore `pre-cutover.dump` into `reka-postgres-0` (`k3s kubectl exec -i -n reka statefulset/reka-postgres -- pg_restore ...`) if migrating existing data, then verify `reka-migrate` succeeds and all pods become Ready.
6. Run the public HTTPS smoke test and an Obsidian sync, streaming response, and microphone recording/upload. Update the host backup unit files and restart the coordinated-backup timer afterwards.
7. Once verified, stop and disable host `postgresql` (and `reka-node-address.service` if present), and remove obsolete `reka-ca` and `reka-core-tls` Secrets, `/etc/reka/postgres`, and any legacy `reka-backup`/`reka-watchdog` CronJobs. Do not remove unrelated certificates or a shared cert-manager installation.

### 2.2 Infrastructure acceptance checks

On a disposable Ubuntu host, repeat bootstrap and firewall installation, reboot, and confirm K3s, WireGuard interfaces, and the firewall recover. Verify authenticated database connections from a local Reka pod to `reka-postgres:5432` succeed, and new connections from public interfaces fail. Verify API port 8080 is not exposed publicly and unrelated pods cannot reach `reka-postgres` or `reka-api` through the namespace policies.

For overlay encryption verification, use a separate disposable two-node K3s cluster with the same WireGuard backend (`REKA_PEER_IPS` set) and dedicated test pods on different nodes. Check handshakes and transfer counters with `wg show`; capture the underlay to verify packets use UDP 51820/51821 and application payloads do not appear in plaintext. Block the peer WireGuard ports and verify cross-node pod connections fail without falling back to plaintext. Repeat with IPv4 and dual-stack networking. These checks require real hosts; chart rendering alone cannot establish encryption or firewall behavior.

---

## 3. Backup & Disaster Recovery

`reka-backup-coordinated.timer` starts a maintenance window **once daily at 03:00 IST** (`Asia/Kolkata`, 21:30 UTC on the preceding day). The timer is persistent, so a missed run can start when the host returns. The script checks repository access, prepares the staging directory and records workload identities and replica counts before pausing traffic.

The API scales to zero first. New client requests see temporary unavailability; active requests have up to 345 seconds to finish during graceful shutdown. Once the API pods exit, ingestion, learning and transcription shut down. Queued work stays in PostgreSQL. After the writer pods exit, the script stops CouchDB, dumps `statefulset/reka-postgres` via `kubectl exec` to `database.dump` (keeping `reka-postgres-0` running while all writers are stopped), and copies the CouchDB `local-path` revision tree to `couchdb.tar`.

Recovery starts CouchDB first and waits for readiness, then resumes the application workloads. Clients can reconnect as soon as the API becomes ready. Restic uploads the staged files off-host, checks the repository and retains the latest three coordinated snapshots using `--group-by host,tags --keep-last 3 --prune`.

### 3.1 Install or update the host backup

Run these commands as root on the database host, from the checkout matching the installed Helm release. Configure `secrets.backup` with the off-host repository URL, restic password, and bucket credentials before installing the chart. Keep the restic password and bucket credentials in a separate secure location so they remain available if the host is lost.

```bash
set -eu
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
apt-get update
apt-get install -y ca-certificates python3 restic tar tzdata

# Stop scheduling and wait for any active backup before replacing its files.
if systemctl is-active --quiet reka-backup-coordinated.timer; then
  systemctl stop reka-backup-coordinated.timer
fi
while true; do
  case "$(systemctl show reka-backup-coordinated.service --property=ActiveState --value 2>/dev/null || true)" in
    activating|active|deactivating|reloading) sleep 1 ;;
    *) break ;;
  esac
done
# Finish recovery from the previous installation before replacing its script.
if [ -f /etc/systemd/system/reka-backup-recover.service ]; then
  systemctl start reka-backup-recover.service
fi

umask 077
install -d -m 0700 /opt/reka /var/lib/reka-backup
helm get values reka --namespace reka --all --output yaml > /opt/reka/private-values.yaml
helm list --namespace reka --filter '^reka$' --output json > /opt/reka/release.json
chmod 0600 /opt/reka/private-values.yaml /opt/reka/release.json

install -d -m 0755 /usr/local/lib/reka
install -m 0644 deploy/host/backup-coordinated.py /usr/local/lib/reka/backup-coordinated.py
install -m 0644 deploy/host/reka-backup-coordinated.service deploy/host/reka-backup-coordinated.timer deploy/host/reka-backup-recover.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now reka-backup-recover.service

# Creates a new repository or verifies access to the existing one.
python3 /usr/local/lib/reka/backup-coordinated.py --init
# Verify an initial backup succeeds before enabling daily scheduling.
systemctl start reka-backup-coordinated.service
systemctl enable --now reka-backup-coordinated.timer
systemctl list-timers reka-backup-coordinated.timer
```

Repeat this setup after each Helm upgrade to refresh the saved deployment values and release metadata. Initialization fails if the repository exists but cannot be opened; it does not overwrite an existing repository. The first backup pauses writers just like a scheduled run.

Monitor `systemctl status reka-backup-coordinated.service`, `journalctl -u reka-backup-coordinated.service`, and `/var/lib/reka-backup/last-success.json`. A failed backup, repository check, or prune leaves the last-success timestamp unchanged.

### 3.2 Interrupted maintenance

The host saves pending restarts in `/var/lib/reka-backup/recovery.json` before scaling each workload down. Normal cleanup, the service stop hook, and boot recovery all use this journal and the same lock. Recovery can run while restic is unavailable. The journal is removed once all affected workloads have resumed.

The stop hook and boot recovery also remove abandoned private `snapshot-*` staging directories from interrupted runs, including older backups that used the same temporary directory layout. Cleanup holds the backup lock and checks the directory name, owner, permissions, and contents before removing files. Encrypted off-host snapshots have their own restic retention policy.

If recovery fails, inspect `journalctl -u reka-backup-coordinated.service -u reka-backup-recover.service`. The recovery service retries every minute after a failed attempt. A changed Kubernetes UID means the workload was replaced during maintenance. In that case, verify the replacement and its intended replica count before clearing its pending entry. Use `systemctl start reka-backup-recover.service` to retry immediately.
