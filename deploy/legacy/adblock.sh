#!/bin/sh
# G5TC opt-in DNS manager v0.2.0. IPv4 and optional IPv6; never flush global chains.
set -eu
umask 077
BASE=/data/g5tc-adblock
LIST=$BASE/devices
SITE=$BASE/site
LOCK=/tmp/g5ad.lock
HEALTH=/tmp/g5ad.health
AG=/data/adguardhome/AdGuardHome
CFG=/data/adguardhome/AdGuardHome.yaml
ACTIVE=g5ad_active
NEXT=g5ad_next
PAUSE=g5ad_pause
CHAIN=G5AD_DNS
TTL=30
MAP=$BASE/devices.mac
V6FILE=$BASE/ipv6
ACTIVE6=g5ad6_active
NEXT6=g5ad6_next
CHAIN6=G5AD6_DNS
V6=
fail() { echo "$*" >&2; exit 1; }
site_vars() {
 case "$1" in
  1) PREFIX=192.168.8;;
  2) PREFIX=192.168.254;;
  *) fail 'Use physical house 1 or 2, not s2s script site number.';;
 esac
 GW=$PREFIX.1; LAN=$PREFIX.0/24
}
valid_ip() {
 case "$1" in "$PREFIX".*) LAST=${1##*.};; *) return 1;; esac
 case "$LAST" in ''|*[!0-9]*|0*) return 1;; esac
 [ "${#LAST}" -le 3 ] && [ "$LAST" -ge 2 ] && [ "$LAST" -le 254 ] && [ "$1" = "$PREFIX.$LAST" ]
}
load() {
 [ -f "$SITE" ] && [ -f "$LIST" ] || fail 'Run install first.'
 site_vars "$(cat "$SITE")"
 V6=
 if [ -f "$V6FILE" ]; then V6=$(cat "$V6FILE"); fi
 [ -z "$V6" ] || v6_syntax "$V6" || fail "Invalid IPv6 configuration."
}
locked() (
 exec 9>"$LOCK"
 flock -x 9 || exit 1
 "$@"
)
ipt() { iptables -w 2 -t nat "$@"; }
ipt6() { ip6tables -w 2 -t nat "$@"; }
v6_syntax() {
 case "$1" in fe80:*) ;; *) return 1;; esac
 case "$1" in *[!0-9a-f:]*|*:::*) return 1;; esac
}
valid_v6() {
 v6_syntax "$1" || return 1
 ip -6 addr show dev br-lan | awk '$1=="inet6" {sub(/\/.*/,"",$2); print $2}' | grep -Fxq "$1"
}
valid_mac() {
 printf '%s\n' "$1" | grep -Eq '^([0-9a-f][02468ace]:)([0-9a-f]{2}:){4}[0-9a-f]{2}$' && [ "$1" != 00:00:00:00:00:00 ]
}
mac_for() {
 [ -f "$MAP" ] || return 0
 awk -v ip="$1" '$1==ip {print $2}' "$MAP"
}
forget_mac() {
 [ -n "$V6" ] && [ -n "$1" ] || return 0
 command -v conntrack >/dev/null 2>&1 || return 0
 for src6 in $(ip -6 neigh show dev br-lan | awk -v mac="$1" '{for(i=2;i<NF;i++) if($i=="lladdr" && tolower($(i+1))==mac) print $1}'); do
  case "$src6" in *:*) ;; *) continue;; esac
  for proto6 in udp tcp; do
   conntrack -D -f ipv6 -p "$proto6" -s "$src6" -d "$V6" --dport 53 >/dev/null 2>&1 || true
  done
 done
}
clear_mac() {
 m=$(mac_for "$1")
 if [ -n "$m" ]; then
  ipset del "$ACTIVE6" "$m" -exist 2>/dev/null || true
  forget_mac "$m"
 fi
}
remove_mapping() {
 [ -f "$MAP" ] || return 0
 t=$(mktemp "$BASE/.mac.XXXXXX")
 awk -v ip="$1" '$1!=ip' "$MAP" > "$t"
 mv "$t" "$MAP"
}
bind_mac() {
 valid_ip "$1" && registered "$1" || fail 'IP must be registered.'
 mac=$(printf '%s' "$2" | tr 'A-F' 'a-f' | tr '-' ':')
 valid_mac "$mac" || fail 'Invalid unicast MAC.'
 if [ -f "$MAP" ] && awk -v ip="$1" -v mac="$mac" '$2==mac && $1!=ip {found=1} END{exit !found}' "$MAP"; then
  fail 'MAC already assigned to another registered IP.'
 fi
 clear_mac "$1"
 remove_mapping "$1"
 printf '%s %s\n' "$1" "$mac" >> "$MAP"
 echo "mapped=$1 $mac (effective after next healthy cycle)"
}
unbind_mac() {
 valid_ip "$1" || fail 'Invalid IP.'
 clear_mac "$1"
 remove_mapping "$1"
 echo "unmapped=$1"
}
sets6() {
 ipset create "$ACTIVE6" hash:mac timeout "$TTL" -exist || return 1
 ipset create "$NEXT6" hash:mac timeout "$TTL" -exist || return 1
}
ensure_rules6() {
 ipt6 -S "$CHAIN6" >/dev/null 2>&1 || ipt6 -N "$CHAIN6" || return 1
 for p6 in udp tcp; do
  ipt6 -C "$CHAIN6" -p "$p6" --dport 53 -m set --match-set "$ACTIVE6" src -j DNAT --to-destination "[$V6]:5354" 2>/dev/null ||
   ipt6 -A "$CHAIN6" -p "$p6" --dport 53 -m set --match-set "$ACTIVE6" src -j DNAT --to-destination "[$V6]:5354" || return 1
 done
 ipt6 -C PREROUTING -i br-lan -d "$V6/128" -j "$CHAIN6" 2>/dev/null ||
  ipt6 -I PREROUTING 1 -i br-lan -d "$V6/128" -j "$CHAIN6" || return 1
}
refresh6_prepare() {
 [ -n "$V6" ] || return 0
 sets6 || return 1
 ipset flush "$NEXT6" || return 1
 changed6=
 if [ -f "$MAP" ]; then
  while read -r addr6 mac6 extra6; do
   [ -z "$extra6" ] && valid_ip "$addr6" && valid_mac "$mac6" && registered "$addr6" || return 1
   if ! ipset test "$PAUSE" "$addr6" >/dev/null 2>&1; then
    ipset add "$NEXT6" "$mac6" timeout "$TTL" -exist || return 1
    if ! ipset test "$ACTIVE6" "$mac6" >/dev/null 2>&1; then changed6="$changed6 $mac6"; fi
   fi
  done < "$MAP"
 fi
 ensure_rules6 || return 1
}
refresh6_commit() {
 [ -n "$V6" ] || return 0
 ipset swap "$NEXT6" "$ACTIVE6" || return 1
 ipset flush "$NEXT6" || return 1
 for mac6 in $changed6; do forget_mac "$mac6"; done
 return 0
}
clear_test6() {
 [ -n "$V6" ] || return 0
 while ipt6 -C PREROUTING -i br-lan -d "$V6/128" -j G5AD6_TEST 2>/dev/null; do
  ipt6 -D PREROUTING -i br-lan -d "$V6/128" -j G5AD6_TEST || return 1
 done
 if ipt6 -S G5AD6_TEST >/dev/null 2>&1; then
  ipt6 -F G5AD6_TEST || return 1
  ipt6 -X G5AD6_TEST || return 1
 fi
 if ipset list g5ad6_test >/dev/null 2>&1; then ipset destroy g5ad6_test || return 1; fi
}
clear_rules6() {
 [ -n "$V6" ] || return 0
 ipset flush "$ACTIVE6" 2>/dev/null || true
 while ipt6 -C PREROUTING -i br-lan -d "$V6/128" -j "$CHAIN6" 2>/dev/null; do
  ipt6 -D PREROUTING -i br-lan -d "$V6/128" -j "$CHAIN6" || return 1
 done
 if ipt6 -S "$CHAIN6" >/dev/null 2>&1; then
  ipt6 -F "$CHAIN6" || return 1
  ipt6 -X "$CHAIN6" || return 1
 fi
}
probe_all() {
 "$BASE/dnsprobe" "$GW:5354" >/dev/null 2>&1 || return 1
 if [ -n "$V6" ]; then
  valid_v6 "$V6" || return 1
  "$BASE/dnsprobe" "[$V6%br-lan]:5354" >/dev/null 2>&1 || return 1
 fi
}

preflight() {
 [ "$(id -u)" = 0 ] || fail 'Root required.'
 [ "$(uname -m)" = aarch64 ] || fail 'ARM64 only.'
 for x in ipset iptables ip flock pidof; do command -v "$x" >/dev/null || fail "Missing: $x"; done
 iptables -V | grep -q '(legacy)' || fail 'iptables legacy required.'
 ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " || fail 'Unexpected br-lan address.'
 [ -x "$AG" ] && [ -f "$CFG" ] && [ -x "$BASE/dnsprobe" ] || fail 'Missing AdGuard/config/probe.'
}
sets() {
 ipset create "$ACTIVE" hash:ip family inet timeout "$TTL" -exist || return 1
 ipset create "$NEXT" hash:ip family inet timeout "$TTL" -exist || return 1
 ipset create "$PAUSE" hash:ip family inet timeout 3600 -exist || return 1
}
ensure_rules() {
 ipt -S "$CHAIN" >/dev/null 2>&1 || ipt -N "$CHAIN" || return 1
 for p in udp tcp; do
  ipt -C "$CHAIN" -p "$p" --dport 53 -m set --match-set "$ACTIVE" src -j DNAT --to-destination "$GW:5354" 2>/dev/null ||
   ipt -A "$CHAIN" -p "$p" --dport 53 -m set --match-set "$ACTIVE" src -j DNAT --to-destination "$GW:5354" || return 1
 done
 ipt -C PREROUTING -i br-lan -s "$LAN" -d "$GW" -j "$CHAIN" 2>/dev/null ||
  ipt -I PREROUTING 1 -i br-lan -s "$LAN" -d "$GW" -j "$CHAIN" || return 1
}
refresh() {
 sets || return 1
 ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " || return 1
 ipset flush "$NEXT" || return 1
 changed=
 while IFS= read -r addr || [ -n "$addr" ]; do
  valid_ip "$addr" || return 1
  if ! ipset test "$PAUSE" "$addr" >/dev/null 2>&1; then
   ipset add "$NEXT" "$addr" timeout "$TTL" -exist || return 1
   if ! ipset test "$ACTIVE" "$addr" >/dev/null 2>&1; then changed="$changed $addr"; fi
  fi
 done < "$LIST"
 ensure_rules || return 1
 refresh6_prepare || return 1
 ipset swap "$NEXT" "$ACTIVE" || return 1
 ipset flush "$NEXT" || return 1
 refresh6_commit || return 1
 for addr in $changed; do forget_dns "$addr"; done
 return 0
}
failopen() {
 ipset flush "$ACTIVE" 2>/dev/null || true
 ipset flush "$ACTIVE6" 2>/dev/null || true
 if grep -q "^healthy " "$HEALTH" 2>/dev/null; then
  while IFS= read -r addr || [ -n "$addr" ]; do
   if valid_ip "$addr"; then forget_dns "$addr"; forget_mac "$(mac_for "$addr")"; fi
  done < "$LIST"
 fi
 printf 'fallback %s\n' "$(date +%s)" > "$HEALTH"
}
tick() {
 # Lock covers health check and refresh to avoid races with pause/removal.
 if probe_all && refresh; then
  printf 'healthy %s\n' "$(date +%s)" > "$HEALTH"
 else
  failopen
 fi
}
watch() {
 load
 trap 'exit 0' INT TERM HUP
 trap 'locked failopen' EXIT
 while :; do
  locked tick || true
  sleep 10
 done
}
registered() { grep -Fxq "$1" "$LIST"; }
forget_dns() {
 if command -v conntrack >/dev/null 2>&1; then
  for p in udp tcp; do
   conntrack -D -f ipv4 -p "$p" -s "$1" -d "$GW" --dport 53 >/dev/null 2>&1 || true
  done
 fi
}
add_device() {
 valid_ip "$1" || fail 'IP outside physical house LAN.'
 if ! registered "$1"; then printf '%s\n' "$1" >> "$LIST"; fi
 echo "registered=$1 (effective after next healthy cycle)"
}
remove_device() {
 valid_ip "$1" || fail 'Invalid IP.'
 clear_mac "$1"
 remove_mapping "$1"
 tmp=$(mktemp "$BASE/.devices.XXXXXX")
 awk -v ip="$1" '$0!=ip' "$LIST" > "$tmp"
 mv "$tmp" "$LIST"
 ipset del "$ACTIVE" "$1" -exist 2>/dev/null || true
 ipset del "$PAUSE" "$1" -exist 2>/dev/null || true
 forget_dns "$1"
 echo "removed=$1"
}
pause_device() {
 valid_ip "$1" && registered "$1" || fail 'IP must be registered.'
 case "$2" in ''|*[!0-9]*|0*) fail 'Duration must be 1..3600 seconds.';; esac
 [ "${#2}" -le 4 ] && [ "$2" -ge 1 ] && [ "$2" -le 3600 ] || fail 'Duration must be 1..3600 seconds.'
 sets || fail 'Could not create runtime sets.'
 ipset add "$PAUSE" "$1" timeout "$2" -exist
 ipset del "$ACTIVE" "$1" -exist
 clear_mac "$1"
 forget_dns "$1"
 echo "paused=$1 seconds=$2"
}
resume_device() {
 valid_ip "$1" && registered "$1" || fail 'IP must be registered.'
 sets || fail 'Could not create runtime sets.'
 ipset del "$PAUSE" "$1" -exist
 forget_mac "$(mac_for "$1")"
 forget_dns "$1"
 echo "resumed=$1 (effective after next healthy cycle)"
}
clear_test() {
 while ipt -C PREROUTING -i br-lan -s "$LAN" -d "$GW" -j G5AD_TEST 2>/dev/null; do
  ipt -D PREROUTING -i br-lan -s "$LAN" -d "$GW" -j G5AD_TEST || return 1
 done
 if ipt -S G5AD_TEST >/dev/null 2>&1; then
  ipt -F G5AD_TEST || return 1
  ipt -X G5AD_TEST || return 1
 fi
 if ipset list g5ad_test >/dev/null 2>&1; then ipset destroy g5ad_test || return 1; fi
}
clear_rules() {
 failopen
 while ipt -C PREROUTING -i br-lan -s "$LAN" -d "$GW" -j "$CHAIN" 2>/dev/null; do
  ipt -D PREROUTING -i br-lan -s "$LAN" -d "$GW" -j "$CHAIN" || return 1
 done
 clear_rules6 || return 1
 for addr in $(cat "$LIST"); do forget_dns "$addr"; forget_mac "$(mac_for "$addr")"; done
}
status() {
 echo "house=$(cat "$SITE") lan=$LAN dns=$GW:5354"
 echo '=== Registered devices ==='; cat "$LIST"
 echo "version=0.2.0 ipv6=${V6:-disabled}"
 echo '=== IPv6 device mappings ==='; if [ -f "$MAP" ]; then cat "$MAP"; fi
 echo '=== Active IPv6 MACs ==='; ipset list "$ACTIVE6" 2>/dev/null || true
 echo '=== IPv6 counters ==='; ipt6 -L "$CHAIN6" -n -v 2>/dev/null || true
 echo '=== Last health check (Unix time) ==='; cat "$HEALTH" 2>/dev/null || true
 echo '=== Active (short-lived) ==='; ipset list "$ACTIVE" 2>/dev/null || true
 echo '=== Paused ==='; ipset list "$PAUSE" 2>/dev/null || true
 echo '=== Counters ==='; ipt -L "$CHAIN" -n -v 2>/dev/null || true
 echo '=== AdGuard PID ==='; pidof AdGuardHome || true
 echo '=== Optional connection cleanup ==='; command -v conntrack || true
}
install() {
 site_vars "$1"; preflight
 [ ! -e /etc/init.d/g5tc-adguard ] && [ ! -e /etc/init.d/g5tc-adblock ] || fail 'Service exists. Do not overwrite.'
 [ ! -e "$SITE" ] || fail 'Existing site file. Do not overwrite.'
 if pidof AdGuardHome >/dev/null 2>&1; then fail 'Stop manually running AdGuardHome first (Ctrl+C).'; fi
 if [ -n "${2:-}" ]; then valid_ip "$2" || fail 'Invalid initial client.'; fi
 # No original services or UCI entries are changed.
 cp -p "$CFG" "$BASE/AdGuardHome.yaml.before-service"
 sets || fail 'ipset preflight failed.'
 clear_test || fail 'Could not clean test rules.'
 printf '%s\n' "$1" > "$SITE"
 : > "$LIST"
 : > "$MAP"
 if [ -n "${2:-}" ]; then add_device "$2"; fi
 cat > /etc/init.d/g5tc-adguard <<'INIT'
#!/bin/sh /etc/rc.common
START=96
STOP=11
USE_PROCD=1
start_service() {
 procd_open_instance
 procd_set_param command /data/adguardhome/AdGuardHome --work-dir /data/adguardhome --config /data/adguardhome/AdGuardHome.yaml --web-addr 127.0.0.1:3000
 procd_set_param respawn 3600 5 5
 procd_set_param stdout 1
 procd_set_param stderr 1
 procd_close_instance
}
INIT
 cat > /etc/init.d/g5tc-adblock <<'INIT'
#!/bin/sh /etc/rc.common
START=97
STOP=9
USE_PROCD=1
start_service() {
 procd_open_instance
 procd_set_param command /data/g5tc-adblock/adblock.sh watch
 procd_set_param respawn 3600 5 5
 procd_set_param stdout 1
 procd_set_param stderr 1
 procd_close_instance
}
INIT
 chmod 755 /etc/init.d/g5tc-adguard /etc/init.d/g5tc-adblock
 /etc/init.d/g5tc-adguard start
 /etc/init.d/g5tc-adblock start
 /etc/init.d/g5tc-adguard enable
 /etc/init.d/g5tc-adblock enable
 echo 'Services configured. Run status after the first health check.'
}
case "${1:-}" in
 install) [ "$#" -ge 2 ] && [ "$#" -le 3 ] || fail 'install HOUSE [initial-IP]'; locked install "$2" "${3:-}";;
 watch) watch;;
 status) load; locked status;;
 add) [ "$#" = 2 ] || fail 'add IP'; load; locked add_device "$2";;
 remove) [ "$#" = 2 ] || fail 'remove IP'; load; locked remove_device "$2";;
 pause) [ "$#" -ge 2 ] && [ "$#" -le 3 ] || fail 'pause IP [seconds]'; load; locked pause_device "$2" "${3:-60}";;
 resume) [ "$#" = 2 ] || fail 'resume IP'; load; locked resume_device "$2";;
 bind-mac) [ "$#" = 3 ] || fail 'bind-mac IP MAC'; load; locked bind_mac "$2" "$3";;
 unbind-mac) [ "$#" = 2 ] || fail 'unbind-mac IP'; load; locked unbind_mac "$2";;
 clear-ipv6-test) load; locked clear_test6;;
 clear) load; locked clear_rules;;
 *) fail 'install HOUSE [IP] | status | add IP | remove IP | pause IP [seconds] | resume IP | bind-mac IP MAC | unbind-mac IP | clear';;
esac
