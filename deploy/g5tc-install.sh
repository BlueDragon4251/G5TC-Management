#!/bin/sh
# Fresh, locally rooted G5TC only. Run from a checksum-verified bundle.
# g5tc-install.sh --house 1|2
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
fail() { echo "ERROR: $*" >&2; exit 1; }
say() { printf '\n=== %s ===\n' "$*"; }
[ "$#" = 2 ] && [ "$1" = --house ] || fail "Usage: sh g5tc-install.sh --house 1|2"
HOUSE=$2
case "$HOUSE" in 1) PREFIX=192.168.8; LEGACY=2;; 2) PREFIX=192.168.254; LEGACY=1;; *) fail "Invalid house";; esac
GW=$PREFIX.1
SRC=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
D=/data/g5tc-deploy
TSROOT=/data/tailscale/tailscale_1.106.4_arm64
SOCK=/tmp/g5tc-tailscaled.sock
TS=$TSROOT/tailscale
AG=/data/adguardhome
AB=/data/g5tc-adblock
S2S=/data/g5tc-s2s
HM=/data/g5tc-manager/g5tc-home-manager
[ -t 0 ] || fail "Run on trusted local interactive SSH"
sh "$SRC/preflight.sh" "$HOUSE"
[ "$(id -u)" = 0 ] && [ "$(uname -m)" = aarch64 ] || fail "Root ARM64 required"
for x in ip iptables ip6tables ipset conntrack flock arping sha256sum uci crontab netstat curl stty; do command -v "$x" >/dev/null || fail "Missing $x"; done
iptables -V | grep -q '(legacy)' || fail "iptables legacy required"
[ "$(cat /proc/sys/net/ipv4/ip_forward)" = 1 ] || fail "IPv4 forwarding off"
[ -z "$(uci changes firewall)" ] && [ -z "$(uci changes dhcp)" ] || fail "Pending UCI changes"
[ "$(df -Pk /data | awk 'END{print $4}')" -ge 786432 ] || fail "Insufficient persistent space"
[ -c /dev/net/tun ] || fail "TUN missing"
# Separate checksummed code bundle and locally supplied third-party binaries.
(cd "$SRC" && sha256sum -c SHA256SUMS) || fail "Bundle checksum"
for f in payload/tailscale payload/tailscaled payload/AdGuardHome payload/dnsprobe payload/lego recipient.txt; do [ -s "$SRC/$f" ] || fail "Missing $f"; done
(cd "$SRC/payload" && sha256sum -c SHA256SUMS) || fail "Payload checksum"
grep -Eq '^age1pq1[0-9a-z]+
for p in "$D" "$TSROOT" "$AG" "$AB" "$S2S" /data/g5tc-manager; do [ ! -L "$p" ] || fail "Unexpected symlink $p"; done
# Fresh deployment ownership marker. Never adopt an unknown installation.
if [ ! -f "$D/house" ]; then
    for p in /data/tailscale/state "$AG/AdGuardHome.yaml" "$AB/site" "$S2S/site" "$HM" /etc/g5tc-web-firewall.sh /etc/g5tc-boot-recovery.sh; do
        [ ! -e "$p" ] || fail "Existing installation: $p"
    done
    mkdir -p "$D"; chmod 700 "$D"
    printf '%s\n' "$HOUSE" > "$D/house"
fi
[ "$(cat "$D/house")" = "$HOUSE" ] || fail "Deployment belongs to another house"
mkdir "$D/.install-lock" 2>/dev/null || fail "Install locked; check for running installer"
trap 'rmdir "$D/.install-lock" 2>/dev/null || :' EXIT
trap 'exit 1' HUP INT TERM
put() {
    [ ! -L "$2" ] || fail "Unexpected symlink $2"
    if [ -e "$2" ]; then cmp -s "$1" "$2" || fail "Existing different file: $2"; return; fi
    cp "$1" "$2.new"; chown root:root "$2.new"; chmod "$3" "$2.new"; mv "$2.new" "$2"
}
wait_listener() {
    i=0
    while [ "$i" -lt 30 ]; do
        if netstat -lnt | awk -v a="$1" '$4==a && /LISTEN/{ok=1} END{exit !ok}'; then return 0; fi
        i=$((i+1)); sleep 1
    done
    fail "Listener not ready: $1"
}
printf "Confirm tailnet policy restricts management access to your authorized devices [y/N]: "
IFS= read -r OK; [ "$OK" = y ] || fail "Tailnet policy not confirmed"
say "Tailscale (new identity)"
mkdir -p "$TSROOT" /data/tailscale/state
chmod 700 /data/tailscale/state "$TSROOT"
put "$SRC/payload/tailscale" "$TS" 700
put "$SRC/payload/tailscaled" "$TSROOT/tailscaled" 700
put "$SRC/legacy/g5tc-tailscale" /etc/init.d/g5tc-tailscale 755
/etc/init.d/g5tc-tailscale enable
if [ ! -S "$SOCK" ]; then /etc/init.d/g5tc-tailscale start; fi
i=0; while [ ! -S "$SOCK" ] && [ "$i" -lt 20 ]; do i=$((i+1)); sleep 1; done
[ -S "$SOCK" ] || fail "Tailscale socket unavailable"
# Install paused restrictive rules BEFORE login; S2S requires only socket, not enrollment.
say "Paused S2S firewall"
mkdir -p "$S2S"; chmod 700 "$S2S"
put "$SRC/legacy/s2s.sh" "$S2S/s2s.sh" 700
if [ -e "$S2S/site" ]; then
    [ "$(cat "$S2S/site")" = "$LEGACY" ] && [ "$(cat "$S2S/mode")" = 0 ] || fail "Unexpected S2S site/mode"
fi
"$S2S/s2s.sh" install "$LEGACY" > "$D/s2s-install.log"
grep -qx 'hooks=first' "$D/s2s-install.log" || fail "S2S hooks"
if [ -z "$("$TS" --socket="$SOCK" ip -4 2>/dev/null || :)" ]; then
    "$TS" --socket="$SOCK" up --hostname="zte-g5tc-house$HOUSE" --accept-dns=false --accept-routes=false --netfilter-mode=off --advertise-routes= --advertise-exit-node=false
fi
TIP=$("$TS" --socket="$SOCK" ip -4)
[ -n "$TIP" ] || fail "Tailscale not enrolled"
"$S2S/s2s.sh" apply
"$S2S/s2s.sh" status | grep -qx 'active=0'
say "AdGuard / opt-in DNS"
mkdir -p "$AG" "$AB"; chmod 700 "$AG" "$AB"
put "$SRC/payload/AdGuardHome" "$AG/AdGuardHome" 700
put "$SRC/payload/dnsprobe" "$AB/dnsprobe" 700
put "$SRC/legacy/adblock.sh" "$AB/adblock.sh" 700
V6=$(ip -6 addr show dev br-lan | awk '$1=="inet6"&&$2~/^fe80:/{sub(/\/.*/,"",$2);print $2;exit}')
[ -n "$V6" ] || fail "No LAN link-local IPv6"
if [ ! -e "$AG/AdGuardHome.yaml" ]; then
    sh "$SRC/adguard-first-run.sh" "$GW" "$V6"
fi
grep -Fq "$GW" "$AG/AdGuardHome.yaml" && grep -Fq "$V6" "$AG/AdGuardHome.yaml" || fail "AdGuard config not bound to target addresses; inspect locally"
if [ ! -e "$AB/ipv6" ]; then printf '%s\n' "$V6" > "$AB/ipv6"; fi
[ "$(cat "$AB/ipv6")" = "$V6" ] || fail "IPv6 binding differs"
if [ ! -e "$AB/site" ]; then "$AB/adblock.sh" install "$HOUSE"; fi
[ "$(cat "$AB/site")" = "$HOUSE" ] || fail "Adblock site mismatch"
for svc in g5tc-adguard g5tc-adblock; do
    /etc/init.d/"$svc" enabled || fail "$svc not enabled; check incomplete installation"
    /etc/init.d/"$svc" status | grep -qx running || /etc/init.d/"$svc" start
done
wait_listener "$GW:5354"
"$AB/dnsprobe" "$GW:5354"
"$AB/dnsprobe" "[$(cat "$AB/ipv6")%br-lan]:5354"
say "Home Manager"
if [ ! -e "$HM" ]; then sh "$SRC/manager/install.sh" "$SRC/manager/g5tc-home-manager"; fi
wait_listener "$GW:9443"
if ! "$HM" adguard-status >/dev/null 2>&1; then sh "$SRC/manager/adguard-setup.sh"; fi
"$HM" adguard-status
say "Remote Master (optional)"
if [ ! -e "$D/remote-enabled" ]; then
    printf "Authorized phone Tailscale IPv4 (empty to skip): "
    IFS= read -r PHONE
    if [ -n "$PHONE" ]; then
        "$HM" remote-admin-config "$PHONE"
        /etc/init.d/g5tc-home-manager restart
        wait_listener "$TIP:9445"
        "$HM" remote-admin-status | grep -qx 'allowlist_rules=verified'
        touch "$D/remote-enabled"
    fi
fi
say "Home Protect Web"
# Initial public TLS pair must be independently issued for this router.
# Never import another router's key or ACME account.
printf "Portal hostname (empty to skip until independently provisioned): "
IFS= read -r HOST
if [ -n "$HOST" ]; then
    printf '%s\n' "$HOST" | grep -Eq '^[a-z0-9][a-z0-9.-]+[a-z0-9]$' || fail "Invalid hostname"
    VIP=$PREFIX.254
    printf "Confirm %s is reserved outside DHCP and unused, and this is the correct lan_dns instance [y/N]: " "$VIP"
    IFS= read -r OK; [ "$OK" = y ] || fail "VIP not confirmed"
    [ "$(uci -q get dhcp.lan_dns || :)" = dnsmasq ] || fail "Expected lan_dns UCI section missing"
    if [ ! -f "$D/web-host" ]; then
        arping -D -I br-lan -c 3 -w 5 "$VIP" || fail "VIP already in use"
        mkdir -p /data/g5tc-manager/acme; chmod 700 /data/g5tc-manager/acme
        put "$SRC/payload/lego" /data/g5tc-manager/acme/lego 700
        if [ -s /data/g5tc-manager/web-cert.pem ] && [ -s /data/g5tc-manager/web-key.pem ]; then
            "$HM" web-config "$HOST" standard-https
        elif [ -s "$SRC/private/web-cert.pem" ] && [ -s "$SRC/private/web-key.pem" ]; then
            put "$SRC/private/web-cert.pem" /data/g5tc-manager/web-cert.pem 600
            put "$SRC/private/web-key.pem" /data/g5tc-manager/web-key.pem 600
            "$HM" web-config "$HOST" standard-https
        else
            sh "$SRC/web-bootstrap.sh" "$HOST"
        fi
        printf '%s\n' "$HOST" > "$D/web-host"
        printf '%s\n' "$VIP" > "$D/web-vip"
    fi
    [ "$(cat "$D/web-host")" = "$HOST" ] && [ "$(cat "$D/web-vip")" = "$VIP" ] || fail "Web profile differs"
    mkdir -p /data/g5tc-manager/acme; chmod 700 /data/g5tc-manager/acme
    put "$SRC/payload/lego" /data/g5tc-manager/acme/lego 700
    put "$SRC/legacy/g5tc-web-firewall.sh" /etc/g5tc-web-firewall.sh 700
    put "$SRC/legacy/g5tc-web-network" /etc/init.d/g5tc-web-network 755
    /etc/init.d/g5tc-home-manager restart
    wait_listener "$GW:9446"
    /etc/init.d/g5tc-web-network start
    /etc/init.d/g5tc-web-network enable
    if uci -q get dhcp.g5tc_protect >/dev/null; then
        [ "$(uci -q get dhcp.g5tc_protect.name)" = "$HOST" ] && [ "$(uci -q get dhcp.g5tc_protect.ip)" = "$VIP" ] || fail "Existing portal DNS differs"
    else
        cp -p /etc/config/dhcp "$D/dhcp.before-web"
        uci set dhcp.g5tc_protect=hostrecord
        uci set dhcp.g5tc_protect.instance=lan_dns
        uci set dhcp.g5tc_protect.name="$HOST"
        uci set dhcp.g5tc_protect.ip="$VIP"
        uci commit dhcp
        /etc/init.d/dnsmasq reload
    fi
    "$HM" adguard-portal
    echo "Verify the portal resolves to $VIP on filtered AND unfiltered clients."
    if ! "$HM" web-acme-status | grep -qx 'enabled=true'; then
        if ! "$HM" web-acme-status | grep -qx 'configured=true'; then sh "$SRC/manager/web-acme-setup.sh"; fi
        "$HM" web-acme-test
        "$HM" web-acme-enable
    fi
fi
say "Boot recovery"
put "$SRC/legacy/g5tc-boot-recovery.sh" /etc/g5tc-boot-recovery.sh 700
# rc.local was the successful trigger on this vendor firmware.
BOOTLINE='/bin/sh /etc/g5tc-boot-recovery.sh --boot </dev/null >/dev/null 2>&1 &'
if ! grep -Fxq "$BOOTLINE" /etc/rc.local; then
    if grep -Fq 'g5tc-boot-recovery.sh' /etc/rc.local; then fail "Conflicting recovery hook"; fi
    [ "$(head -n 1 /etc/rc.local)" = '#!/bin/sh' ] || fail "Unexpected rc.local shebang"
    [ ! -e "$D/rc.local.before" ] || fail "Existing rc.local rollback copy"
    cp -p /etc/rc.local "$D/rc.local.before"
    chmod 600 "$D/rc.local.before"
    TMP=$(mktemp /etc/.g5tc-rc-local.XXXXXX)
    awk -v line="$BOOTLINE" 'NR==1 {print; print line; next} {print}' /etc/rc.local > "$TMP"
    if ! sh -n "$TMP"; then rm -f "$TMP"; fail "rc.local syntax"; fi
    chmod 700 "$TMP"; chown root:root "$TMP"
    mv "$TMP" /etc/rc.local
fi
say "Encrypted baseline"
sh "$SRC/backup/install-backup.sh" "$SRC/recipient.txt"
echo "Export baseline to Windows and verify before enabling cron:"
echo "/data/g5tc-backup/ensure-schedule.sh && touch $D/backup-enabled"
echo "Pairing both routers requires a separate authorized operation using fresh TLS fingerprints and the shared peer key."
echo "Install stages completed; verify mesh, WAN, DNS, portal and remote Master. S2S remains paused."
echo "No automatic reboot; no WOL or guest WLAN changes."
 "$SRC/recipient.txt" || fail "Public recipient required"
[ -f /data/g5tc-credentials/root-verified ] && [ -f /data/g5tc-credentials/agent-changed ] || fail "Run credential rotation and independent SSH verification using Install-House.ps1 first"
for p in "$D" "$TSROOT" "$AG" "$AB" "$S2S" /data/g5tc-manager; do [ ! -L "$p" ] || fail "Unexpected symlink $p"; done
# Fresh deployment ownership marker. Never adopt an unknown installation.
if [ ! -f "$D/house" ]; then
    for p in /data/tailscale/state "$AG/AdGuardHome.yaml" "$AB/site" "$S2S/site" "$HM" /etc/g5tc-web-firewall.sh /etc/g5tc-boot-recovery.sh; do
        [ ! -e "$p" ] || fail "Existing installation: $p"
    done
    mkdir -p "$D"; chmod 700 "$D"
    printf '%s\n' "$HOUSE" > "$D/house"
fi
[ "$(cat "$D/house")" = "$HOUSE" ] || fail "Deployment belongs to another house"
mkdir "$D/.install-lock" 2>/dev/null || fail "Install locked; check for running installer"
trap 'rmdir "$D/.install-lock" 2>/dev/null || :' EXIT
trap 'exit 1' HUP INT TERM
put() {
    [ ! -L "$2" ] || fail "Unexpected symlink $2"
    if [ -e "$2" ]; then cmp -s "$1" "$2" || fail "Existing different file: $2"; return; fi
    cp "$1" "$2.new"; chown root:root "$2.new"; chmod "$3" "$2.new"; mv "$2.new" "$2"
}
wait_listener() {
    i=0
    while [ "$i" -lt 30 ]; do
        if netstat -lnt | awk -v a="$1" '$4==a && /LISTEN/{ok=1} END{exit !ok}'; then return 0; fi
        i=$((i+1)); sleep 1
    done
    fail "Listener not ready: $1"
}
printf "Confirm tailnet policy restricts management access to your authorized devices [y/N]: "
IFS= read -r OK; [ "$OK" = y ] || fail "Tailnet policy not confirmed"
say "Tailscale (new identity)"
mkdir -p "$TSROOT" /data/tailscale/state
chmod 700 /data/tailscale/state "$TSROOT"
put "$SRC/payload/tailscale" "$TS" 700
put "$SRC/payload/tailscaled" "$TSROOT/tailscaled" 700
put "$SRC/legacy/g5tc-tailscale" /etc/init.d/g5tc-tailscale 755
/etc/init.d/g5tc-tailscale enable
if [ ! -S "$SOCK" ]; then /etc/init.d/g5tc-tailscale start; fi
i=0; while [ ! -S "$SOCK" ] && [ "$i" -lt 20 ]; do i=$((i+1)); sleep 1; done
[ -S "$SOCK" ] || fail "Tailscale socket unavailable"
# Install paused restrictive rules BEFORE login; S2S requires only socket, not enrollment.
say "Paused S2S firewall"
mkdir -p "$S2S"; chmod 700 "$S2S"
put "$SRC/legacy/s2s.sh" "$S2S/s2s.sh" 700
if [ -e "$S2S/site" ]; then
    [ "$(cat "$S2S/site")" = "$LEGACY" ] && [ "$(cat "$S2S/mode")" = 0 ] || fail "Unexpected S2S site/mode"
fi
"$S2S/s2s.sh" install "$LEGACY" > "$D/s2s-install.log"
grep -qx 'hooks=first' "$D/s2s-install.log" || fail "S2S hooks"
if [ -z "$("$TS" --socket="$SOCK" ip -4 2>/dev/null || :)" ]; then
    "$TS" --socket="$SOCK" up --hostname="zte-g5tc-house$HOUSE" --accept-dns=false --accept-routes=false --netfilter-mode=off --advertise-routes= --advertise-exit-node=false
fi
TIP=$("$TS" --socket="$SOCK" ip -4)
[ -n "$TIP" ] || fail "Tailscale not enrolled"
"$S2S/s2s.sh" apply
"$S2S/s2s.sh" status | grep -qx 'active=0'
say "AdGuard / opt-in DNS"
mkdir -p "$AG" "$AB"; chmod 700 "$AG" "$AB"
put "$SRC/payload/AdGuardHome" "$AG/AdGuardHome" 700
put "$SRC/payload/dnsprobe" "$AB/dnsprobe" 700
put "$SRC/legacy/adblock.sh" "$AB/adblock.sh" 700
V6=$(ip -6 addr show dev br-lan | awk '$1=="inet6"&&$2~/^fe80:/{sub(/\/.*/,"",$2);print $2;exit}')
[ -n "$V6" ] || fail "No LAN link-local IPv6"
if [ ! -e "$AG/AdGuardHome.yaml" ]; then
    sh "$SRC/adguard-first-run.sh" "$GW" "$V6"
fi
grep -Fq "$GW" "$AG/AdGuardHome.yaml" && grep -Fq "$V6" "$AG/AdGuardHome.yaml" || fail "AdGuard config not bound to target addresses; inspect locally"
if [ ! -e "$AB/ipv6" ]; then printf '%s\n' "$V6" > "$AB/ipv6"; fi
[ "$(cat "$AB/ipv6")" = "$V6" ] || fail "IPv6 binding differs"
if [ ! -e "$AB/site" ]; then "$AB/adblock.sh" install "$HOUSE"; fi
[ "$(cat "$AB/site")" = "$HOUSE" ] || fail "Adblock site mismatch"
for svc in g5tc-adguard g5tc-adblock; do
    /etc/init.d/"$svc" enabled || fail "$svc not enabled; check incomplete installation"
    /etc/init.d/"$svc" status | grep -qx running || /etc/init.d/"$svc" start
done
wait_listener "$GW:5354"
"$AB/dnsprobe" "$GW:5354"
"$AB/dnsprobe" "[$(cat "$AB/ipv6")%br-lan]:5354"
say "Home Manager"
if [ ! -e "$HM" ]; then sh "$SRC/manager/install.sh" "$SRC/manager/g5tc-home-manager"; fi
wait_listener "$GW:9443"
if ! "$HM" adguard-status >/dev/null 2>&1; then sh "$SRC/manager/adguard-setup.sh"; fi
"$HM" adguard-status
say "Remote Master (optional)"
if [ ! -e "$D/remote-enabled" ]; then
    printf "Authorized phone Tailscale IPv4 (empty to skip): "
    IFS= read -r PHONE
    if [ -n "$PHONE" ]; then
        "$HM" remote-admin-config "$PHONE"
        /etc/init.d/g5tc-home-manager restart
        wait_listener "$TIP:9445"
        "$HM" remote-admin-status | grep -qx 'allowlist_rules=verified'
        touch "$D/remote-enabled"
    fi
fi
say "Home Protect Web"
# Initial public TLS pair must be independently issued for this router.
# Never import another router's key or ACME account.
printf "Portal hostname (empty to skip until independently provisioned): "
IFS= read -r HOST
if [ -n "$HOST" ]; then
    printf '%s\n' "$HOST" | grep -Eq '^[a-z0-9][a-z0-9.-]+[a-z0-9]$' || fail "Invalid hostname"
    VIP=$PREFIX.254
    printf "Confirm %s is reserved outside DHCP and unused, and this is the correct lan_dns instance [y/N]: " "$VIP"
    IFS= read -r OK; [ "$OK" = y ] || fail "VIP not confirmed"
    [ "$(uci -q get dhcp.lan_dns || :)" = dnsmasq ] || fail "Expected lan_dns UCI section missing"
    if [ ! -f "$D/web-host" ]; then
        arping -D -I br-lan -c 3 -w 5 "$VIP" || fail "VIP already in use"
        mkdir -p /data/g5tc-manager/acme; chmod 700 /data/g5tc-manager/acme
        put "$SRC/payload/lego" /data/g5tc-manager/acme/lego 700
        if [ -s /data/g5tc-manager/web-cert.pem ] && [ -s /data/g5tc-manager/web-key.pem ]; then
            "$HM" web-config "$HOST" standard-https
        elif [ -s "$SRC/private/web-cert.pem" ] && [ -s "$SRC/private/web-key.pem" ]; then
            put "$SRC/private/web-cert.pem" /data/g5tc-manager/web-cert.pem 600
            put "$SRC/private/web-key.pem" /data/g5tc-manager/web-key.pem 600
            "$HM" web-config "$HOST" standard-https
        else
            sh "$SRC/web-bootstrap.sh" "$HOST"
        fi
        printf '%s\n' "$HOST" > "$D/web-host"
        printf '%s\n' "$VIP" > "$D/web-vip"
    fi
    [ "$(cat "$D/web-host")" = "$HOST" ] && [ "$(cat "$D/web-vip")" = "$VIP" ] || fail "Web profile differs"
    mkdir -p /data/g5tc-manager/acme; chmod 700 /data/g5tc-manager/acme
    put "$SRC/payload/lego" /data/g5tc-manager/acme/lego 700
    put "$SRC/legacy/g5tc-web-firewall.sh" /etc/g5tc-web-firewall.sh 700
    put "$SRC/legacy/g5tc-web-network" /etc/init.d/g5tc-web-network 755
    /etc/init.d/g5tc-home-manager restart
    wait_listener "$GW:9446"
    /etc/init.d/g5tc-web-network start
    /etc/init.d/g5tc-web-network enable
    if uci -q get dhcp.g5tc_protect >/dev/null; then
        [ "$(uci -q get dhcp.g5tc_protect.name)" = "$HOST" ] && [ "$(uci -q get dhcp.g5tc_protect.ip)" = "$VIP" ] || fail "Existing portal DNS differs"
    else
        cp -p /etc/config/dhcp "$D/dhcp.before-web"
        uci set dhcp.g5tc_protect=hostrecord
        uci set dhcp.g5tc_protect.instance=lan_dns
        uci set dhcp.g5tc_protect.name="$HOST"
        uci set dhcp.g5tc_protect.ip="$VIP"
        uci commit dhcp
        /etc/init.d/dnsmasq reload
    fi
    "$HM" adguard-portal
    echo "Verify the portal resolves to $VIP on filtered AND unfiltered clients."
    if ! "$HM" web-acme-status | grep -qx 'enabled=true'; then
        if ! "$HM" web-acme-status | grep -qx 'configured=true'; then sh "$SRC/manager/web-acme-setup.sh"; fi
        "$HM" web-acme-test
        "$HM" web-acme-enable
    fi
fi
say "Boot recovery"
put "$SRC/legacy/g5tc-boot-recovery.sh" /etc/g5tc-boot-recovery.sh 700
# rc.local was the successful trigger on this vendor firmware.
BOOTLINE='/bin/sh /etc/g5tc-boot-recovery.sh --boot </dev/null >/dev/null 2>&1 &'
if ! grep -Fxq "$BOOTLINE" /etc/rc.local; then
    if grep -Fq 'g5tc-boot-recovery.sh' /etc/rc.local; then fail "Conflicting recovery hook"; fi
    [ "$(head -n 1 /etc/rc.local)" = '#!/bin/sh' ] || fail "Unexpected rc.local shebang"
    [ ! -e "$D/rc.local.before" ] || fail "Existing rc.local rollback copy"
    cp -p /etc/rc.local "$D/rc.local.before"
    chmod 600 "$D/rc.local.before"
    TMP=$(mktemp /etc/.g5tc-rc-local.XXXXXX)
    awk -v line="$BOOTLINE" 'NR==1 {print; print line; next} {print}' /etc/rc.local > "$TMP"
    if ! sh -n "$TMP"; then rm -f "$TMP"; fail "rc.local syntax"; fi
    chmod 700 "$TMP"; chown root:root "$TMP"
    mv "$TMP" /etc/rc.local
fi
say "Encrypted baseline"
sh "$SRC/backup/install-backup.sh" "$SRC/recipient.txt"
echo "Export baseline to Windows and verify before enabling cron:"
echo "/data/g5tc-backup/ensure-schedule.sh && touch $D/backup-enabled"
echo "Pairing both routers requires a separate authorized operation using fresh TLS fingerprints and the shared peer key."
echo "Install stages completed; verify mesh, WAN, DNS, portal and remote Master. S2S remains paused."
echo "No automatic reboot; no WOL or guest WLAN changes."
