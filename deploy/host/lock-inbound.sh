#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || exit 1
install -d -m 0755 /etc/reka
cat >/etc/reka/inbound.nft <<'EOF'
table inet reka_inbound {
 chain input {
  type filter hook input priority 10; policy drop;
  # Database access must stay within this host, including existing connections.
  iifname != "lo" iifname != "cni0" tcp dport 5432 drop
  ct state established,related accept
  iifname "lo" accept
  meta l4proto { icmp, ipv6-icmp } accept
  iifname "cni0" ip saddr 10.42.0.0/16 ip daddr 10.10.0.1 tcp dport 5432 accept
  iifname { "cni0", "flannel-wg", "flannel-wg-v6" } ip saddr 10.42.0.0/16 tcp dport { 6443, 10250 } accept
  iifname { "cni0", "flannel-wg", "flannel-wg-v6" } ip6 saddr fd42:42::/56 tcp dport { 6443, 10250 } accept
 }
}
EOF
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
Before=k3s.service
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/reka/inbound.nft
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable reka-inbound
echo 'All new public TCP/UDP inbound traffic is denied. Outbound Tunnel connections remain allowed.'
