#!/bin/sh
set -eu
# Run from the host console: bootstrap installs the inbound-deny firewall.
umask 077
[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
: "${K3S_VERSION:?Set K3S_VERSION to a reviewed release (vMAJOR.MINOR.PATCH+k3sN)}"
: "${K3S_INSTALL_SHA256:?Set K3S_INSTALL_SHA256 to the reviewed install script checksum}"
NODE_NAME="${REKA_NODE_NAME:-reka}"
printf '%s\n' "$K3S_VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+\+k3s[0-9]+$' || { echo 'Invalid K3S_VERSION.' >&2; exit 1; }
printf '%s\n' "$K3S_INSTALL_SHA256" | grep -Eq '^[a-fA-F0-9]{64}$' || { echo 'Invalid K3S_INSTALL_SHA256.' >&2; exit 1; }
printf '%s\n' "$NODE_NAME" | grep -Eq '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$' || { echo 'Invalid REKA_NODE_NAME.' >&2; exit 1; }
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = 24.04 ] || { echo 'Ubuntu 24.04 is required.' >&2; exit 1; }

printf 'Database password (secrets.databasePassword): ' >&2
stty -echo 2>/dev/null || true
read -r DB_PASSWORD
stty echo 2>/dev/null || true
printf '\n' >&2
[ "${#DB_PASSWORD}" -ge 32 ] || { echo 'The password must have at least 32 characters.' >&2; exit 1; }

apt-get update
apt-get install -y ca-certificates curl postgresql postgresql-client nftables iproute2 kmod wireguard-tools python3 restic tar tzdata
modprobe wireguard
printf 'wireguard\n' >/etc/modules-load.d/reka-wireguard.conf
install -d -m 0700 /etc/rancher/k3s
install -d -m 0755 /etc/reka

cat >/etc/systemd/system/reka-node-address.service <<'EOF'
[Unit]
Description=Reka private node address
Before=k3s.service postgresql.service
After=network-online.target
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -c '/usr/sbin/ip link show reka-node >/dev/null 2>&1 || /usr/sbin/ip link add reka-node type dummy; /usr/sbin/ip address replace 10.10.0.1/32 dev reka-node; /usr/sbin/ip link set reka-node up'
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable reka-node-address
systemctl restart reka-node-address

node_ipv4=$(ip -4 route get 1.1.1.1 | sed -n 's/.* src \([^ ]*\).*/\1/p' | head -1)
[ -n "$node_ipv4" ] || { echo 'A routable node IPv4 address is required.' >&2; exit 1; }
node_ip="$node_ipv4"
cluster_cidr="10.42.0.0/16"
service_cidr="10.43.0.0/16"
extra=""
node_ipv6=$(ip -6 route get 2606:4700:4700::1111 2>/dev/null | sed -n 's/.* src \([^ ]*\).*/\1/p' | head -1)
if [ -n "$node_ipv6" ]; then
    node_ip="$node_ip,$node_ipv6"
    cluster_cidr="$cluster_cidr,fd42:42::/56"
    service_cidr="$service_cidr,fd42:43::/112"
    extra='flannel-ipv6-masq: true'
    printf 'nameserver 2606:4700:4700::1111\nnameserver 1.1.1.1\n' >/etc/reka/resolv.conf
else
    printf 'nameserver 1.1.1.1\nnameserver 1.0.0.1\n' >/etc/reka/resolv.conf
fi
cat >/etc/rancher/k3s/config.yaml <<EOF
resolv-conf: "/etc/reka/resolv.conf"
write-kubeconfig-mode: "0600"
secrets-encryption: true
node-name: "$NODE_NAME"
flannel-backend: wireguard-native
node-ip: "$node_ip"
advertise-address: "$node_ipv4"
disable:
  - traefik
  - servicelb
cluster-cidr: "$cluster_cidr"
service-cidr: "$service_cidr"
kubelet-arg:
  - "container-log-max-size=10Mi"
  - "container-log-max-files=3"
  - "kube-reserved=cpu=150m,memory=512Mi"
  - "system-reserved=cpu=100m,memory=384Mi"
  - "eviction-hard=memory.available<200Mi,nodefs.available<10%"
$extra
EOF
curl --fail --silent --show-error --location https://get.k3s.io -o /etc/reka/install-k3s.sh
printf '%s  %s\n' "$K3S_INSTALL_SHA256" /etc/reka/install-k3s.sh | sha256sum --check --status
INSTALL_K3S_VERSION="$K3S_VERSION" sh /etc/reka/install-k3s.sh
systemctl restart k3s
k3s kubectl wait --for=create "node/$NODE_NAME" --timeout=180s
k3s kubectl wait --for=condition=Ready "node/$NODE_NAME" --timeout=180s
ip link show flannel-wg >/dev/null
if [ -n "$node_ipv6" ]; then ip link show flannel-wg-v6 >/dev/null; fi

# Install the host boundary before enabling plaintext database access.
sh "$(dirname "$0")/lock-inbound.sh"
install -d -m 0755 /etc/systemd/system/k3s.service.d
printf '[Unit]\nRequires=reka-inbound.service reka-node-address.service\nAfter=reka-inbound.service reka-node-address.service\n' >/etc/systemd/system/k3s.service.d/reka.conf

pg_version=$(pg_lsclusters --no-header | awk 'NR==1 {print $1}')
[ -n "$pg_version" ] || { echo 'PostgreSQL cluster not found.' >&2; exit 1; }
pg_dir="/etc/postgresql/$pg_version/main"
cat >"$pg_dir/conf.d/reka.conf" <<'EOF'
listen_addresses = '127.0.0.1,10.10.0.1'
max_connections = 100
shared_buffers = '128MB'
work_mem = '2MB'
maintenance_work_mem = '32MB'
password_encryption = 'scram-sha-256'
ssl = off
log_statement = 'none'
log_error_verbosity = 'terse'
log_parameter_max_length = 0
log_parameter_max_length_on_error = 0
EOF
chmod 0644 "$pg_dir/conf.d/reka.conf"
# Replace the previous managed rule as well when bootstrapping an existing host.
sed -i '/^# reka pod access$/,+1d' "$pg_dir/pg_hba.conf"
printf '\n# reka pod access\nhostnossl reka reka 10.42.0.0/16 scram-sha-256\n' >>"$pg_dir/pg_hba.conf"
install -d -m 0755 "/etc/systemd/system/postgresql@$pg_version-main.service.d"
printf '[Unit]\nRequires=reka-node-address.service reka-inbound.service\nAfter=reka-node-address.service reka-inbound.service\n' >"/etc/systemd/system/postgresql@$pg_version-main.service.d/reka.conf"
systemctl daemon-reload
systemctl enable --now "postgresql@$pg_version-main"
systemctl restart "postgresql@$pg_version-main"

escaped=$(printf '%s' "$DB_PASSWORD" | sed "s/'/''/g")
runuser -u postgres -- psql -v ON_ERROR_STOP=1 -q <<EOF
DO \$\$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'reka') THEN
    CREATE ROLE reka LOGIN;
  END IF;
END \$\$;
ALTER ROLE reka WITH LOGIN PASSWORD '$escaped';
EOF
if ! runuser -u postgres -- psql -tAc "SELECT 1 FROM pg_database WHERE datname='reka'" | grep -q 1; then
    runuser -u postgres -- createdb --owner reka reka
fi
unset DB_PASSWORD escaped

echo
echo "K3s WireGuard and host PostgreSQL are ready. Set Helm nodeName to $NODE_NAME."
echo 'Public inbound traffic is denied. Cloudflare Tunnel supplies public HTTPS access.'
echo 'After installing the Helm release, complete the host backup setup in docs/operations.md section 3.'
