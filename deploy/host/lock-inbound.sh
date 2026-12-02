#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || exit 1
install -d -m 0755 /etc/reka

ALLOW_SSH="${REKA_ALLOW_SSH:-0}"
PEER_IPS="${REKA_PEER_IPS:-}"

ssh_rule=""
case "$ALLOW_SSH" in
  1|true|yes) ssh_rule="  tcp dport 22 accept" ;;
  0|false|no|"") ;;
  *) echo "Invalid REKA_ALLOW_SSH value: $ALLOW_SSH" >&2; exit 1 ;;
esac

peer_rules=""
if [ -n "$PEER_IPS" ]; then
    peer_rules=$(python3 - "$PEER_IPS" <<'PY'
import ipaddress, re, sys
v4, v6 = [], []
for raw in re.split(r"[\s,]+", sys.argv[1].strip()):
    if not raw:
        continue
    addr = ipaddress.ip_address(raw)
    (v4 if addr.version == 4 else v6).append(str(addr))
lines = []
if v4:
    s = ", ".join(v4)
    lines.append(f"  ip saddr {{ {s} }} udp dport {{ 51820, 51821 }} accept")
    lines.append(f"  ip saddr {{ {s} }} tcp dport {{ 6443, 10250 }} accept")
if v6:
    s = ", ".join(v6)
    lines.append(f"  ip6 saddr {{ {s} }} udp dport {{ 51820, 51821 }} accept")
    lines.append(f"  ip6 saddr {{ {s} }} tcp dport {{ 6443, 10250 }} accept")
print("\n".join(lines))
PY
)
fi

{
    cat <<'EOF'
table inet reka_inbound {
 chain input {
  type filter hook input priority 10; policy drop;
  ct state established,related accept
  iifname "lo" accept
  meta l4proto { icmp, ipv6-icmp } accept
EOF
    [ -z "$ssh_rule" ] || printf '%s\n' "$ssh_rule"
    [ -z "$peer_rules" ] || printf '%s\n' "$peer_rules"
    cat <<'EOF'
  iifname { "cni0", "flannel-wg", "flannel-wg-v6" } ip saddr 10.42.0.0/16 tcp dport { 6443, 10250 } accept
  iifname { "cni0", "flannel-wg", "flannel-wg-v6" } ip6 saddr fd42:42::/56 tcp dport { 6443, 10250 } accept
 }
}
EOF
} >/etc/reka/inbound.nft

# Replace the rules in one transaction so reapplying cannot leave an open window.
if nft list table inet reka_inbound >/dev/null 2>&1; then
    { printf 'delete table inet reka_inbound\n'; cat /etc/reka/inbound.nft; } | nft -f -
else
    nft -f /etc/reka/inbound.nft
fi

cat >/etc/systemd/system/reka-inbound.service <<'EOF'
[Unit]
Description=Reka public inbound deny policy
After=network-online.target
Before=k3s.service k3s-agent.service
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/reka/inbound.nft
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable reka-inbound
echo 'Public inbound policy applied. Outbound Tunnel connections remain allowed.'
