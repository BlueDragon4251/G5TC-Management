#!/bin/sh

PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077

LOG=/tmp/g5tc-boot.log
LOCK=/tmp/g5tc-boot.lock
BIN=/data/g5tc-manager/g5tc-home-manager
case "$(cat /data/g5tc-adblock/site)" in
    1) PREFIX=192.168.8;;
    2) PREFIX=192.168.254;;
    *) exit 1;;
esac
GW=$PREFIX.1
LAN=$PREFIX.0/24
VIP=$(cat /data/g5tc-deploy/web-vip 2>/dev/null || :)
TSCLI=/data/tailscale/tailscale_1.106.4_arm64/tailscale
SOCK=/tmp/g5tc-tailscaled.sock
TS=
web_enabled() { [ -n "$VIP" ] && "$BIN" web-status 2>/dev/null | grep -qx 'standard_https=true'; }
remote_enabled() { [ -s /data/g5tc-deploy/remote-enabled ]; }

mkdir "$LOCK" 2>/dev/null || exit 0
trap 'rmdir "$LOCK"' EXIT
trap 'exit 1' INT TERM
trap '' HUP

exec >> "$LOG" 2>&1

log() {
    echo "$(date '+%Y-%m-%d %H:%M:%S') $*"
}

running() {
    /etc/init.d/"$1" status 2>/dev/null | grep -qx running
}

ensure() {
    if ! running "$1"; then
        if /etc/init.d/"$1" enabled; then
            log "Starting $1"
            /etc/init.d/"$1" start >/dev/null 2>&1
        fi
    fi
}

listener() {
    netstat -lnt 2>/dev/null |
        awk -v addr="$1" '$4==addr && /LISTEN/ {ok=1} END{exit !ok}'
}

s2s_ok() {
    /data/g5tc-s2s/s2s.sh status 2>/dev/null |
        grep -qx 'hooks=first'
}

web_ok() {
    ip -4 addr show dev br-lan | grep -Fq "inet $VIP/32 " &&
    iptables -w 2 -C INPUT -d "$VIP/32" -j DROP &&
    iptables -w 2 -t nat -C PREROUTING \
        -i br-lan -s "$LAN" -d "$VIP/32" \
        -p tcp --dport 443 \
        -j DNAT --to-destination "$GW:9446"
}

log "Recovery started"

MAX=1

if [ "${1:-}" = "--boot" ]; then
    MAX=12

    N=0
    while [ "$N" -lt 60 ]; do
        read -r UP REST < /proc/uptime

        if [ "${UP%%.*}" -ge 120 ] &&
           grep -q ' /data ext4 ' /proc/mounts &&
           ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " &&
           ubus -t 3 list service 2>/dev/null | grep -qx service &&
           [ -x "$BIN" ]; then
            break
        fi

        N=$((N+1))
        sleep 5
    done

    if [ "$N" -ge 60 ]; then
        log "ERROR: Boot prerequisites unavailable"
        exit 1
    fi
fi

PASS=1

while [ "$PASS" -le "$MAX" ]; do
    log "Recovery check $PASS"

    ensure g5tc-tailscale

    if ! s2s_ok; then
        log "Restoring Site-to-Site firewall"
        sh /etc/g5tc-s2s-firewall.sh
    fi

    ensure g5tc-adguard
    ensure g5tc-adblock
    ensure g5tc-home-manager

    if web_enabled && s2s_ok && ! web_ok; then
        log "Restoring Home Protect HTTPS network"
        sh /etc/g5tc-web-firewall.sh
    fi

    sleep 5

    FAILED=0

    for svc in g5tc-tailscale g5tc-adguard g5tc-adblock g5tc-home-manager; do
        if running "$svc"; then
            log "OK: $svc"
        else
            log "NOT READY: $svc"
            FAILED=1
        fi
    done

    TS=$("$TSCLI" --socket="$SOCK" ip -4 2>/dev/null || :)
    if [ -z "$TS" ] || ! ip -4 addr show dev tailscale0 2>/dev/null | grep -Fq "inet $TS/32 "; then
        log "NOT READY: Tailscale address"
        FAILED=1
    fi

    if ! s2s_ok; then
        log "NOT READY: Site-to-Site hooks"
        FAILED=1
    fi

    if ! "$BIN" adguard-status >/dev/null 2>&1; then
        log "NOT READY: AdGuard API"
        FAILED=1
    fi

    if remote_enabled && ! "$BIN" remote-admin-status 2>/dev/null | grep -qx 'allowlist_rules=verified'; then
        log "NOT READY: Remote administration"
        FAILED=1
    fi

    ADDRS="$GW:9443"
    if remote_enabled; then ADDRS="$ADDRS $TS:9445"; fi
    if web_enabled; then ADDRS="$ADDRS $GW:9446"; fi
    for addr in $ADDRS; do
        if listener "$addr"; then
            log "OK: $addr"
        else
            log "NOT READY: $addr"
            FAILED=1
        fi
    done

    if web_enabled && ! web_ok; then
        log "NOT READY: Web network"
        FAILED=1
    fi

    if [ "$FAILED" = 0 ]; then
        if [ ! -e /data/g5tc-deploy/backup-enabled ]; then
            log "Backup schedule not enabled by operator"
        elif /bin/sh /data/g5tc-backup/ensure-schedule.sh; then
            log "OK: Backup schedule"
        else
            log "WARNING: Backup schedule recovery failed"
        fi
        log "SUCCESS: All recovery checks passed"
        exit 0
    fi

    PASS=$((PASS+1))
    [ "$PASS" -gt "$MAX" ] || sleep 15
done

log "ERROR: Recovery incomplete"
exit 1
