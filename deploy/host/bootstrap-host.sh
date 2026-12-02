#!/bin/sh
set -eu
# Run from the host console (or with REKA_ALLOW_SSH=1 over SSH): installs the inbound-deny firewall.
umask 077
[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
: "${K3S_VERSION:?Set K3S_VERSION to a reviewed release (vMAJOR.MINOR.PATCH+k3sN)}"
: "${K3S_INSTALL_SHA256:?Set K3S_INSTALL_SHA256 to the reviewed install script checksum}"
NODE_NAME="${REKA_NODE_NAME:-reka}"
K3S_URL="${REKA_K3S_URL:-}"
K3S_TOKEN="${REKA_K3S_TOKEN:-}"
printf '%s\n' "$K3S_VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+\+k3s[0-9]+$' || { echo 'Invalid K3S_VERSION.' >&2; exit 1; }
printf '%s\n' "$K3S_INSTALL_SHA256" | grep -Eq '^[a-fA-F0-9]{64}$' || { echo 'Invalid K3S_INSTALL_SHA256.' >&2; exit 1; }
printf '%s\n' "$NODE_NAME" | grep -Eq '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$' || { echo 'Invalid REKA_NODE_NAME.' >&2; exit 1; }
if [ -n "$K3S_URL" ] && [ -z "$K3S_TOKEN" ]; then
    echo 'Set REKA_K3S_TOKEN when joining a cluster via REKA_K3S_URL.' >&2
    exit 1
fi
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = 24.04 ] || { echo 'Ubuntu 24.04 is required.' >&2; exit 1; }

apt-get update
apt-get install -y ca-certificates curl nftables iproute2 kmod wireguard-tools python3 restic tar tzdata
modprobe wireguard
printf 'wireguard\n' >/etc/modules-load.d/reka-wireguard.conf
install -d -m 0700 /etc/rancher/k3s
install -d -m 0755 /etc/reka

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

if [ -z "$K3S_URL" ]; then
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
else
    cat >/etc/rancher/k3s/config.yaml <<EOF
resolv-conf: "/etc/reka/resolv.conf"
node-name: "$NODE_NAME"
node-ip: "$node_ip"
kubelet-arg:
  - "container-log-max-size=10Mi"
  - "container-log-max-files=3"
  - "kube-reserved=cpu=150m,memory=512Mi"
  - "system-reserved=cpu=100m,memory=384Mi"
  - "eviction-hard=memory.available<200Mi,nodefs.available<10%"
EOF
fi

sh "$(dirname "$0")/lock-inbound.sh"

curl --fail --silent --show-error --location https://get.k3s.io -o /etc/reka/install-k3s.sh
printf '%s  %s\n' "$K3S_INSTALL_SHA256" /etc/reka/install-k3s.sh | sha256sum --check --status

if [ -z "$K3S_URL" ]; then
    install -d -m 0755 /etc/systemd/system/k3s.service.d
    printf '[Unit]\nRequires=reka-inbound.service\nAfter=reka-inbound.service\n' >/etc/systemd/system/k3s.service.d/reka.conf
    systemctl daemon-reload
    INSTALL_K3S_VERSION="$K3S_VERSION" sh /etc/reka/install-k3s.sh
    systemctl restart k3s
    k3s kubectl wait --for=create "node/$NODE_NAME" --timeout=180s
    k3s kubectl wait --for=condition=Ready "node/$NODE_NAME" --timeout=180s
    wait_link() {
        i=0
        while ! ip link show "$1" >/dev/null 2>&1; do
            i=$((i + 1))
            [ "$i" -lt 30 ] || { echo "Timed out waiting for interface $1." >&2; return 1; }
            sleep 1
        done
    }
    wait_link flannel-wg
    if [ -n "$node_ipv6" ]; then wait_link flannel-wg-v6; fi
    echo
    echo "K3s WireGuard server is ready. Set Helm nodeName to $NODE_NAME."
    echo 'Public inbound traffic is denied. Cloudflare Tunnel supplies public HTTPS access.'
    echo 'After installing the Helm release, complete the host backup setup in docs/operations.md section 3.'
else
    install -d -m 0755 /etc/systemd/system/k3s-agent.service.d
    printf '[Unit]\nRequires=reka-inbound.service\nAfter=reka-inbound.service\n' >/etc/systemd/system/k3s-agent.service.d/reka.conf
    systemctl daemon-reload
    INSTALL_K3S_VERSION="$K3S_VERSION" K3S_URL="$K3S_URL" K3S_TOKEN="$K3S_TOKEN" sh /etc/reka/install-k3s.sh
    systemctl restart k3s-agent
    echo
    echo "K3s WireGuard agent $NODE_NAME joined $K3S_URL."
fi
