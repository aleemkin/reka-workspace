#!/bin/sh
# Prepares an Ubuntu 24.04 host as a K3s server with a private PostgreSQL.
# Run as root from the provider console. It purchases nothing.
#
# Required environment:
#   K3S_VERSION          reviewed K3s release, e.g. v1.33.4+k3s1
#   K3S_INSTALL_SHA256   reviewed SHA256 of https://get.k3s.io
# Optional:
#   REKA_NAMESPACE       Kubernetes namespace for Reka (default: reka)
#
# The script asks for the database password (secrets.databasePassword) and
# prints the PostgreSQL CA certificate to put in secrets.databaseCA.
set -eu
umask 077
[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
: "${K3S_VERSION:?Set K3S_VERSION to a reviewed release (vMAJOR.MINOR.PATCH+k3sN)}"
: "${K3S_INSTALL_SHA256:?Set K3S_INSTALL_SHA256 to the reviewed install script checksum}"
NAMESPACE="${REKA_NAMESPACE:-reka}"
printf '%s\n' "$K3S_VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+\+k3s[0-9]+$' || { echo 'Invalid K3S_VERSION.' >&2; exit 1; }
printf '%s\n' "$K3S_INSTALL_SHA256" | grep -Eq '^[a-fA-F0-9]{64}$' || { echo 'Invalid K3S_INSTALL_SHA256.' >&2; exit 1; }
printf '%s\n' "$NAMESPACE" | grep -Eq '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$' || { echo 'Invalid REKA_NAMESPACE.' >&2; exit 1; }
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = 24.04 ] || { echo 'Ubuntu 24.04 is required.' >&2; exit 1; }

printf 'Database password (secrets.databasePassword): ' >&2
stty -echo 2>/dev/null || true
read -r DB_PASSWORD
stty echo 2>/dev/null || true
printf '\n' >&2
[ "${#DB_PASSWORD}" -ge 32 ] || { echo 'The password must have at least 32 characters.' >&2; exit 1; }

apt-get update
apt-get install -y ca-certificates curl openssl postgresql postgresql-client nftables iproute2
install -d -m 0700 /etc/rancher/k3s
install -d -m 0755 /etc/reka

# A stable private address for PostgreSQL. K3s uses the routable node address
# because its network-policy controller must resolve the real node subnet.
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
# Reapply the address even if a previous oneshot unit is still marked active.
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

# PostgreSQL server certificate for the in-cluster name reka-postgres.<namespace>.
pg_version=$(pg_lsclusters --no-header | awk 'NR==1 {print $1}')
[ -n "$pg_version" ] || { echo 'PostgreSQL cluster not found.' >&2; exit 1; }
pg_dir="/etc/postgresql/$pg_version/main"
tls=/etc/reka/postgres
install -d -o postgres -g postgres -m 0700 "$tls"
if [ ! -f "$tls/ca.crt" ]; then
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 \
        -subj '/CN=reka-postgres-ca' -keyout "$tls/ca.key" -out "$tls/ca.crt"
fi
host="reka-postgres.$NAMESPACE.svc.cluster.local"
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$host" \
    -keyout "$tls/tls.key" -out "$tls/tls.csr"
printf 'subjectAltName=DNS:%s,DNS:reka-postgres.%s.svc,IP:10.10.0.1\nextendedKeyUsage=serverAuth\n' "$host" "$NAMESPACE" >"$tls/ext.cnf"
openssl x509 -req -in "$tls/tls.csr" -CA "$tls/ca.crt" -CAkey "$tls/ca.key" -CAcreateserial \
    -days 825 -extfile "$tls/ext.cnf" -out "$tls/tls.crt"
rm -f "$tls/tls.csr" "$tls/ext.cnf"
chown postgres:postgres "$tls"/*
chmod 0600 "$tls"/*.key
chmod 0644 "$tls"/*.crt

cat >"$pg_dir/conf.d/reka.conf" <<'EOF'
listen_addresses = '127.0.0.1,10.10.0.1'
max_connections = 100
shared_buffers = '128MB'
work_mem = '2MB'
maintenance_work_mem = '32MB'
password_encryption = 'scram-sha-256'
ssl = on
ssl_cert_file = '/etc/reka/postgres/tls.crt'
ssl_key_file = '/etc/reka/postgres/tls.key'
log_statement = 'none'
log_error_verbosity = 'terse'
log_parameter_max_length = 0
log_parameter_max_length_on_error = 0
EOF
chmod 0644 "$pg_dir/conf.d/reka.conf"
# Only the application role, over TLS, from the pod network.
if ! grep -q '# reka pod access' "$pg_dir/pg_hba.conf"; then
    printf '\n# reka pod access\nhostssl reka reka 10.42.0.0/16 scram-sha-256\n' >>"$pg_dir/pg_hba.conf"
fi
install -d -m 0755 "/etc/systemd/system/postgresql@$pg_version-main.service.d"
printf '[Unit]\nRequires=reka-node-address.service\nAfter=reka-node-address.service\n' >"/etc/systemd/system/postgresql@$pg_version-main.service.d/reka.conf"
systemctl daemon-reload
systemctl enable --now "postgresql@$pg_version-main"
systemctl restart "postgresql@$pg_version-main"

# The password reaches psql on stdin, never in argv or the environment of other processes.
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
echo 'K3s and PostgreSQL are ready. Put this certificate in secrets.databaseCA:'
cat "$tls/ca.crt"
echo 'After confirming console access, run lock-inbound.sh to close public inbound traffic.'
