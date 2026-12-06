#!/bin/sh
# G5TC site-to-site policy v1. IPv4 only. Requires fw3/iptables legacy.
# Install on both owned routers; never use on a router with another VPN manager
# that manages the same Tailscale interfaces/rules.
set -eu
umask 077
BASE=/data/g5tc-s2s
SELF=$BASE/s2s.sh
SITEFILE=$BASE/site
LIST=$BASE/blacklist
MODE=$BASE/mode
TS=/data/tailscale/tailscale_1.106.4_arm64/tailscale
SOCK=/tmp/g5tc-tailscaled.sock
IN=G5S2S_IN
FWD=G5S2S_FWD
MSS=G5S2S_MSS
CG=100.64.0.0/10
INCLUDE=/etc/g5tc-s2s-firewall.sh
INIT=/etc/init.d/g5tc-s2s
LOCK=/tmp/g5tc-s2s.lock
fail() { printf '%s\n' "$*" >&2; exit 1; }
site_vars() {
    case "$1" in
        1) PREFIX=192.168.254; OTHER=192.168.8;;
        2) PREFIX=192.168.8; OTHER=192.168.254;;
        *) fail 'Standort muss 1 oder 2 sein.';;
    esac
    LOCAL=$PREFIX.0/24; REMOTE=$OTHER.0/24; GW=$PREFIX.1
}
check_ip() {
    case "$1" in "$PREFIX".*) LAST=${1##*.};; *) return 1;; esac
    case "$LAST" in ''|*[!0-9]*|0* ) return 1;; esac
    [ ${#LAST} -le 3 ] && [ "$LAST" -ge 2 ] && [ "$LAST" -le 254 ] && [ "$1" = "$PREFIX.$LAST" ]
}
load() {
    [ -f "$SITEFILE" ] && [ -f "$LIST" ] && [ -f "$MODE" ] || fail 'Zuerst install 1 oder install 2.'
    SITE=$(cat "$SITEFILE"); site_vars "$SITE"
    ACTIVE=$(cat "$MODE")
    case "$ACTIVE" in 0|1) ;; *) fail 'Ungueltige Modusdatei';; esac
    while IFS= read -r IP || [ -n "$IP" ]; do
        check_ip "$IP" || fail 'Ungueltiger Blacklist-Eintrag.'
    done < "$LIST"
}
lock() {
    i=0
    until mkdir "$LOCK" 2>/dev/null; do
        i=$((i+1)); [ "$i" -lt 12 ] || fail 'S2S-Sperre belegt; keine parallelen Aenderungen.'
        sleep 1
    done
    trap 'rm -rf "$LOCK"' EXIT
    trap 'exit 1' HUP INT TERM
}
preflight() {
    [ "$(id -u)" = 0 ] || fail 'Root erforderlich.'
    for CMD in iptables iptables-restore ip uci awk grep sort; do
        command -v "$CMD" >/dev/null || fail "Fehlt: $CMD"
    done
    iptables -V | grep -q '(legacy)' || fail 'Nur iptables legacy wird unterstuetzt.'
    ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " || fail "br-lan muss $GW/24 besitzen. LAN-IP zuerst in Original-WebUI einstellen."
    [ "$(cat /proc/sys/net/ipv4/ip_forward)" = 1 ] || fail 'IPv4 forwarding ist aus. Keine automatische Sysctl-Aenderung.'
}
# Exact built-in jumps only. Generate a single atomic filter transaction;
# never flush global chains or accept unrestricted WAN traffic.
remove_jumps() {
    tab=$1; parent=$2; child=$3
    iptables -t "$tab" -S "$parent" | awk -v p="$parent" -v c="$child" '$0=="-A " p " -j " c {print "-D " p " -j " c}'
}
filter_rules() {
    printf '*filter\n:%s - [0:0]\n:%s - [0:0]\n-F %s\n-F %s\n' "$IN" "$FWD" "$IN" "$FWD"
    remove_jumps filter INPUT "$IN"
    remove_jumps filter FORWARD "$FWD"
    printf '%s\n' "-I INPUT 1 -j $IN" "-I FORWARD 1 -j $FWD"
    # Direct router management remains available to authenticated tailnet peers.
    # Site peers may access the LAN gateway on the same limited management ports.
    printf '%s\n' "-A $IN ! -i tailscale0 -j RETURN"
    printf '%s\n' "-A $IN -m conntrack --ctstate INVALID -j DROP"
    printf '%s\n' "-A $IN -s $CG -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT"
    if [ "$ACTIVE" = 1 ]; then printf '%s\n' "-A $IN -s $REMOTE -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT"; fi
    for PORT in 80 443 2222 8080 9090; do
        printf '%s\n' "-A $IN -s $CG -d $CG -p tcp --dport $PORT -j ACCEPT" "-A $IN -s $CG -d $GW -p tcp --dport $PORT -j ACCEPT"
        if [ "$ACTIVE" = 1 ]; then
            printf '%s\n' "-A $IN -s $REMOTE -d $GW -p tcp --dport $PORT -j ACCEPT"
        fi
    done
    printf '%s\n' "-A $IN -s $CG -d $CG -p icmp -j ACCEPT" "-A $IN -s $CG -d $GW -p icmp -j ACCEPT"
    if [ "$ACTIVE" = 1 ]; then printf '%s\n' "-A $IN -s $REMOTE -d $GW -p icmp -j ACCEPT"; fi
    printf '%s\n' "-A $IN -j DROP"
    # Drop both directions for local excluded IPs BEFORE any established rule.
    while IFS= read -r IP || [ -n "$IP" ]; do
        printf '%s\n' "-A $FWD -i br-lan -s $IP -o tailscale0 -j DROP" "-A $FWD -i tailscale0 -o br-lan -d $IP -j DROP"
    done < "$LIST"
    # Never send traffic for the other home out the normal WAN when its route is absent.
    printf '%s\n' "-A $FWD -i br-lan -s $LOCAL -d $REMOTE ! -o tailscale0 -j DROP"
    if [ "$ACTIVE" = 1 ]; then
        printf '%s\n' \
          "-A $FWD -i tailscale0 -o br-lan -m conntrack --ctstate INVALID -j DROP" \
          "-A $FWD -i br-lan -o tailscale0 -m conntrack --ctstate INVALID -j DROP" \
          "-A $FWD -i br-lan -o tailscale0 -s $LOCAL -d $REMOTE -j ACCEPT" \
          "-A $FWD -i tailscale0 -o br-lan -s $REMOTE -d $LOCAL -j ACCEPT" \
          "-A $FWD -i tailscale0 -o br-lan -s $CG -d $LOCAL -j ACCEPT" \
          "-A $FWD -i br-lan -o tailscale0 -s $LOCAL -d $CG -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT"
    fi
    printf '%s\n' "-A $FWD -i tailscale0 -j DROP" "-A $FWD -o tailscale0 -j DROP" "-A $FWD -j RETURN" COMMIT
}
mangle_rules() {
    printf '*mangle\n:%s - [0:0]\n-F %s\n' "$MSS" "$MSS"
    remove_jumps mangle FORWARD "$MSS"
    printf '%s\n' "-I FORWARD 1 -j $MSS"
    printf '%s\n' "-A $MSS -i br-lan -o tailscale0 -s $LOCAL -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu" "-A $MSS -j RETURN" COMMIT
}
apply_rules() (
    preflight
    filter_rules > "$LOCK/filter.rules"
    iptables-restore -w 5 --noflush --test < "$LOCK/filter.rules" || return 1
    iptables-restore -w 5 --noflush < "$LOCK/filter.rules" || return 1
    # Remove the exact temporary rule used in the earlier Point 3, if present.
    # The new early chain already enforces the policy before this old rule.
    while iptables -C forwarding_rule -i tailscale0 -o br-lan -s "$CG" -d "$LOCAL" -j ACCEPT 2>/dev/null; do
        iptables -D forwarding_rule -i tailscale0 -o br-lan -s "$CG" -d "$LOCAL" -j ACCEPT || break
    done
    mangle_rules > "$LOCK/mangle.rules"
    if iptables-restore -w 5 --noflush --test < "$LOCK/mangle.rules" && iptables-restore -w 5 --noflush < "$LOCK/mangle.rules"; then
        :
    else
        echo 'WARNUNG: TCP MSS-Anpassung nicht eingerichtet; MTU bei Tests pruefen.' >&2
    fi
)
status() {
    load
    printf 'version=1\nsite=%s\nlocal=%s\nremote=%s\nactive=%s\n' "$SITE" "$LOCAL" "$REMOTE" "$ACTIVE"
    while IFS= read -r IP || [ -n "$IP" ]; do printf 'blocked=%s\n' "$IP"; done < "$LIST"
    if [ "$(iptables -S INPUT | awk '/^-A INPUT /{print;exit}')" = "-A INPUT -j $IN" ] && [ "$(iptables -S FORWARD | awk '/^-A FORWARD /{print;exit}')" = "-A FORWARD -j $FWD" ]; then
        echo 'hooks=first'
    else echo 'hooks=missing_or_displaced'; fi
    if iptables -t mangle -C FORWARD -j "$MSS" 2>/dev/null && iptables -t mangle -C "$MSS" -i br-lan -o tailscale0 -s "$LOCAL" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null; then echo 'mss=1'; else echo 'mss=0'; fi
    if ip route show table 52 2>/dev/null | grep -F "$REMOTE" | grep -Fq 'dev tailscale0'; then echo 'remote_route=1'; else echo 'remote_route=0'; fi
    if [ "$(uci -q get firewall.g5tc_s2s.path || :)" = "$INCLUDE" ] && "$INIT" enabled 2>/dev/null; then echo 'persistent=1'; else echo 'persistent=0'; fi
}
install_policy() {
    site_vars "$1"; preflight
    [ -x "$SELF" ] || fail "Skript zuerst nach $SELF kopieren."
    [ -x "$TS" ] && [ -S "$SOCK" ] || fail 'Tailscale-Dienst zuerst installieren und anmelden (bekannter Pfad/Socket).'
    [ -z "$(uci changes firewall)" ] || fail 'Offene Firewall-UCI-Aenderungen; zuerst klaeren.'
    if [ -e "$SITEFILE" ]; then
        [ "$(cat "$SITEFILE")" = "$1" ] || fail 'Vorhandene Installation gehoert zu anderem Standort.'
        # Resume interrupted installation; do not overwrite existing foreign hooks.
        if [ -e "$INCLUDE" ]; then grep -Fqx '/data/g5tc-s2s/s2s.sh apply' "$INCLUDE" || fail 'Fremder Firewall-Hook'; fi
        if [ -e "$INIT" ]; then grep -Fqx 'start() { /data/g5tc-s2s/s2s.sh apply; }' "$INIT" || fail 'Fremder Startdienst'; fi
        if uci -q get firewall.g5tc_s2s >/dev/null; then [ "$(uci -q get firewall.g5tc_s2s.path)" = "$INCLUDE" ] || fail 'Fremder UCI-Abschnitt'; fi
    else
        [ ! -e "$INCLUDE" ] && [ ! -e "$INIT" ] && ! uci -q get firewall.g5tc_s2s >/dev/null || fail 'Namenskonflikt bei Installation.'
        # Refuse name collisions with unrelated firewall chains.
        for C in "$IN" "$FWD"; do if iptables -S "$C" >/dev/null 2>&1; then fail "Chain existiert bereits: $C"; fi; done
        if iptables -t mangle -S "$MSS" >/dev/null 2>&1; then fail 'MSS-Chain existiert bereits.'; fi
        cp -p /etc/config/firewall "$BASE/firewall.before-install"; chmod 600 "$BASE/firewall.before-install"
        : > "$LIST"; printf '0\n' > "$MODE"; printf '%s\n' "$1" > "$SITEFILE"
    fi
    load
    # Prepare the paused firewall first, before enabling any new subnet routing.
    apply_rules || fail 'Firewall-Installation fehlgeschlagen; keine Routen aktiviert. apply nach Fehlerbehebung.'
    cat > "$INCLUDE" <<'HOOK'
#!/bin/sh
/data/g5tc-s2s/s2s.sh apply
HOOK
    chmod 700 "$INCLUDE"
    cat > "$INIT" <<'INITFILE'
#!/bin/sh /etc/rc.common
START=98
start() { /data/g5tc-s2s/s2s.sh apply; }
INITFILE
    chmod 755 "$INIT"
    uci set firewall.g5tc_s2s=include
    uci set firewall.g5tc_s2s.type=script
    uci set firewall.g5tc_s2s.path="$INCLUDE"
    uci set firewall.g5tc_s2s.reload=1
    uci set firewall.g5tc_s2s.family=ipv4
    uci commit firewall
    "$INIT" enable
    status
}
change_list() {
    OP=$1; IP=$2
    check_ip "$IP" || fail "Nur lokale Host-IPs $PREFIX.2 bis $PREFIX.254."
    cp "$LIST" "$LOCK/old"
    case "$OP" in
      add) { cat "$LIST"; printf '%s\n' "$IP"; } | sort -u > "$LOCK/new";;
      remove) awk -v ip="$IP" '$0!=ip' "$LIST" > "$LOCK/new";;
    esac
    # Copy to the same filesystem for atomic rename.
    cp "$LOCK/new" "$BASE/.blacklist.new"; mv "$BASE/.blacklist.new" "$LIST"
    if ! apply_rules; then
        cp "$LOCK/old" "$BASE/.blacklist.new"; mv "$BASE/.blacklist.new" "$LIST"
        apply_rules || echo 'WARNUNG: Wiederherstellung der Firewall nicht bestaetigt.' >&2
        fail 'Blacklist-Aenderung fehlgeschlagen.'
    fi
    status
}
set_mode() {
    printf '%s\n' "$1" > "$BASE/.mode.new"; mv "$BASE/.mode.new" "$MODE"; ACTIVE=$1
}
case "${1:-}" in
  install) [ "$#" = 2 ] || fail 'install 1|2'; mkdir -p "$BASE"; chmod 700 "$BASE"; lock; install_policy "$2";;
  status) [ "$#" = 1 ] || fail 'status'; status;;
  apply) [ "$#" = 1 ] || fail 'apply'; lock; load; apply_rules;;
  add|remove) [ "$#" = 2 ] || fail 'add/remove IP'; lock; load; change_list "$1" "$2";;
  enable)
    [ "$#" = 1 ] || fail 'enable'; lock; load; preflight
    [ -x "$TS" ] && [ -S "$SOCK" ] || fail 'Tailscale nicht erreichbar.'
    # Install restrictive firewall first; advertising routes is the second step.
    set_mode 1
    if ! apply_rules; then set_mode 0; apply_rules || :; fail 'Firewall nicht angewandt; Routing nicht aktiviert.'; fi
    if ! "$TS" --socket="$SOCK" set --advertise-routes="$LOCAL" --accept-routes=true --snat-subnet-routes=false --stateful-filtering=false --netfilter-mode=off --shields-up=false --accept-dns=false --advertise-exit-node=false --exit-node=; then
        set_mode 0; apply_rules || :; fail 'Tailscale-Einstellungen fehlgeschlagen; Weiterleitung pausiert.'
    fi
    # Switching netfilter mode may move hooks; reapply after the preference change.
    if ! apply_rules; then
        set_mode 0; apply_rules || :
        "$TS" --socket="$SOCK" set --advertise-routes= --accept-routes=false || :
        fail 'Firewall nach Tailscale-Aenderung nicht bestaetigt; Weiterleitung pausiert.'
    fi
    status;;
  pause)
    [ "$#" = 1 ] || fail 'pause'; lock; load; set_mode 0; apply_rules || fail 'Firewall-Pause nicht bestaetigt.'
    "$TS" --socket="$SOCK" set --advertise-routes= --accept-routes=false || echo 'WARNUNG: Route konnte nicht zurueckgezogen werden.' >&2
    status;;
  *) printf 'G5TC Site-to-Site: install 1|2; add IP; remove IP; enable; pause; apply; status\n'; exit 2;;
esac
