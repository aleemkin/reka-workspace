#!/bin/sh
# Run on the new Ubuntu 24.04 VPS from its provider console. No cloud purchases.
set -eu
umask 077
[ "$(id -u)" = 0 ] || { echo 'Run as root on the target VPS.' >&2; exit 1; }
: "${K3S_VERSION:?Set an explicitly reviewed K3s release, format vMAJOR.MINOR.PATCH+k3sBUILD}"
: "${K3S_INSTALL_SHA256:?Set the reviewed SHA256 of the K3s install script}"
: "${REKA_SECRETS_DIR:?Set an absolute protected directory containing deployment secrets}"
printf '%s\n' "$K3S_VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+\+k3s[0-9]+$' || { echo 'Invalid K3s release.' >&2; exit 1; }
printf '%s\n' "$K3S_INSTALL_SHA256" | grep -Eq '^[a-fA-F0-9]{64}$' || { echo 'Invalid install script SHA256.' >&2; exit 1; }
case "$REKA_SECRETS_DIR" in /*) ;; *) echo 'Absolute secret directory required' >&2; exit 1;; esac
[ -f "$REKA_SECRETS_DIR/database-password" ] && [ -f "$REKA_SECRETS_DIR/pki/postgres/tls.key" ] || { echo 'Prepare secrets and PKI first.' >&2; exit 1; }
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = 24.04 ] || { echo 'This bootstrap supports Ubuntu 24.04.' >&2; exit 1; }
apt-get update
apt-get install -y ca-certificates curl postgresql postgresql-client nftables python3 iproute2
install -d -m 0700 /etc/rancher/k3s /etc/reka
# A stable private host address works even on an IPv6-only VPS.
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
systemctl enable --now reka-node-address
cat >/etc/rancher/k3s/config.yaml <<'EOF'
resolv-conf: "/etc/reka/resolv.conf"
write-kubeconfig-mode: "0600"
secrets-encryption: true
node-ip: "10.10.0.1"
advertise-address: "10.10.0.1"
disable:
  - traefik
  - servicelb
cluster-cidr: "10.42.0.0/16"
service-cidr: "10.43.0.0/16"
kubelet-arg:
  - "container-log-max-size=10Mi"
  - "container-log-max-files=3"
  - "kube-reserved=cpu=150m,memory=512Mi"
  - "system-reserved=cpu=100m,memory=384Mi"
  - "eviction-hard=memory.available<200Mi,nodefs.available<10%"
EOF
node_ipv6=$(ip -6 route get 2606:4700:4700::1111 2>/dev/null | sed -n 's/.* src \([^ ]*\).*/\1/p' | head -1)
if [ -n "$node_ipv6" ]; then
    printf 'nameserver 2606:4700:4700::1111\nnameserver 1.1.1.1\n' >/etc/reka/resolv.conf
    python3 - "$node_ipv6" <<'PY'
import ipaddress, sys
from pathlib import Path
ip = str(ipaddress.IPv6Address(sys.argv[1]))
p = Path('/etc/rancher/k3s/config.yaml')
s = p.read_text().replace('node-ip: "10.10.0.1"', 'node-ip: "10.10.0.1,' + ip + '"')
s = s.replace('cluster-cidr: "10.42.0.0/16"', 'cluster-cidr: "10.42.0.0/16,fd42:42::/56"')
s = s.replace('service-cidr: "10.43.0.0/16"', 'service-cidr: "10.43.0.0/16,fd42:43::/112"')
p.write_text(s + 'flannel-ipv6-masq: true\n')
PY
else
    printf 'nameserver 1.1.1.1\nnameserver 1.0.0.1\n' >/etc/reka/resolv.conf
fi
curl --fail --silent --show-error --location https://get.k3s.io -o /etc/reka/install-k3s.sh
printf '%s  %s\n' "$K3S_INSTALL_SHA256" /etc/reka/install-k3s.sh | sha256sum --check --status
INSTALL_K3S_VERSION="$K3S_VERSION" sh /etc/reka/install-k3s.sh
# CoreDNS needs working recursive DNS over IPv6 as well as IPv4.
pg_version=$(pg_lsclusters --no-header | awk 'NR==1 {print $1}')
[ -n "$pg_version" ] || { echo 'PostgreSQL cluster not found' >&2; exit 1; }
pg_dir="/etc/postgresql/$pg_version/main"
install -d -o postgres -g postgres -m 0700 /etc/reka/postgres
install -o postgres -g postgres -m 0600 "$REKA_SECRETS_DIR/pki/postgres/tls.key" /etc/reka/postgres/tls.key
install -o postgres -g postgres -m 0644 "$REKA_SECRETS_DIR/pki/postgres/tls.crt" /etc/reka/postgres/tls.crt
cat >"$pg_dir/conf.d/reka.conf" <<'EOF'
listen_addresses = '127.0.0.1,10.10.0.1'
max_connections = 60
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
# Only the application database/role over TLS from pods; no public PG binding.
if ! grep -q '# reka pod access' "$pg_dir/pg_hba.conf"; then
    printf '\n# reka pod access\nhostssl reka reka 10.42.0.0/16 scram-sha-256\n' >>"$pg_dir/pg_hba.conf"
fi
install -d -m 0755 "/etc/systemd/system/postgresql@$pg_version-main.service.d"
printf '[Unit]\nRequires=reka-node-address.service\nAfter=reka-node-address.service\n' >"/etc/systemd/system/postgresql@$pg_version-main.service.d/reka.conf"
systemctl daemon-reload
systemctl enable --now postgresql
systemctl restart postgresql
# Password enters psql through stdin, never shell interpolation or argv.
python3 - "$REKA_SECRETS_DIR/database-password" <<'PY'
from pathlib import Path
import subprocess, sys
secret = Path(sys.argv[1]).read_text().strip()
if len(secret) < 32 or '\n' in secret or '\r' in secret:
    raise SystemExit('Database password must contain at least 32 characters')
q = "'" + secret.replace("'", "''") + "'"
sql = "SELECT 'CREATE ROLE reka LOGIN' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='reka')\n\\gexec\n"
sql += 'ALTER ROLE reka PASSWORD ' + q + ';\n'
sql += "SELECT 'CREATE DATABASE reka OWNER reka' WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname='reka')\n\\gexec\n"
subprocess.run(['runuser','-u','postgres','--','psql','--no-psqlrc','--set','ON_ERROR_STOP=1'],input=sql,text=True,check=True,stdout=subprocess.DEVNULL)
PY
echo 'K3s and node PostgreSQL prepared. Apply secrets and initialize the application next.'
echo 'Close public inbound traffic using lock-inbound.sh after confirming provider-console access.'
