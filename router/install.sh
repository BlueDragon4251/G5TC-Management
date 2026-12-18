#!/bin/sh
# Usage: sh install.sh /path/to/ARM64/g5tc-home-manager
set -eu
umask 077
BASE=/data/g5tc-manager
BIN=$BASE/g5tc-home-manager
SERVICE=/etc/init.d/g5tc-home-manager
[ "$(id -u)" = 0 ] && [ "$(uname -m)" = aarch64 ] || { echo "Root ARM64 required"; exit 1; }
[ "$#" = 1 ] && [ -f "$1" ] || { echo "Supply built ARM64 binary"; exit 1; }
for x in ip iptables ip6tables ipset conntrack; do command -v "$x" >/dev/null || exit 1; done
[ -x /data/g5tc-adblock/dnsprobe ] && [ -s /data/g5tc-adblock/ipv6 ] || { echo "Tested Adblock v0.2 required"; exit 1; }
[ ! -e "$BIN" ] && [ ! -e "$SERVICE" ] || { echo "Already installed; do not overwrite live service"; exit 1; }
mkdir -p "$BASE"
chmod 700 "$BASE"
cp "$1" "$BIN"
chmod 700 "$BIN"
"$BIN" init
cat > "$SERVICE" <<'EOF'
#!/bin/sh /etc/rc.common
START=99
STOP=10
USE_PROCD=1
start_service() {
 if [ -x /data/g5tc-manager/ota-rescue ]; then /data/g5tc-manager/ota-rescue ota-recover || return 1; fi
 procd_open_instance
 procd_set_param command /data/g5tc-manager/g5tc-home-manager serve
 procd_set_param env PATH=/usr/sbin:/usr/bin:/sbin:/bin
 procd_set_param respawn 3600 5 5
 procd_set_param stdout 1
 procd_set_param stderr 1
 procd_close_instance
}
stop_service() {
 ipset flush g5hp_active 2>/dev/null || true
}
EOF
chmod 755 "$SERVICE"
"$SERVICE" start
"$SERVICE" enable
echo "Router fingerprint (share this, not the admin token):"
"$BIN" fingerprint
echo "Verify listener and log before testing. Only local LAN TCP 9443."
