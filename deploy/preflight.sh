#!/bin/sh
# Read-only post-root inventory. No credential/config dumps.
set -eu
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
[ "$(id -u)" = 0 ] || { echo "Root required"; exit 1; }
[ "$(uname -m)" = aarch64 ] || { echo "ARM64 required"; exit 1; }
case "${1:-}" in 1) GW=192.168.8.1;; 2) GW=192.168.254.1;; *) echo "Usage: sh preflight.sh 1|2"; exit 1;; esac
ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " || { echo "House mismatch"; exit 1; }
grep -q ' /data ext4 ' /proc/mounts || { echo "Persistent data unavailable"; exit 1; }
echo "house=$1"
uname -m
df -h /data /tmp
for x in ip iptables ip6tables ipset conntrack crontab curl wget sha256sum; do
    if command -v "$x" >/dev/null; then echo "$x=present"; else echo "$x=missing"; fi
done
for x in g5tc-tailscale g5tc-adguard g5tc-adblock g5tc-s2s g5tc-home-manager g5tc-web-network; do
    if [ -f "/etc/init.d/$x" ]; then echo "$x=installed"; else echo "$x=missing"; fi
done
for x in /data/g5tc-adblock/adblock.sh /data/g5tc-adblock/dnsprobe /data/g5tc-s2s/s2s.sh /etc/g5tc-s2s-firewall.sh /etc/g5tc-web-firewall.sh /etc/g5tc-boot-recovery.sh; do
    if [ -f "$x" ]; then echo "$x=present"; else echo "$x=missing"; fi
done
echo "preflight_complete=true"
