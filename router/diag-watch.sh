#!/bin/sh
# G5TC-WATCH-2: Beide Router, mit oder ohne laufende V3.
# sh -s -- start | status | stop   (jeweils eine Aktion)
# Ohne Autostart. Keine Aenderungen an V3, Netzwerk oder Routerdiensten.
# /data/g5tc-diag/watch.log und watch.prev, je ca. 6 MiB.
# Bei Rotation wird nur die aeltere Watch-Generation ersetzt.
# Speicherformat: V3-Minutenwerte, ergaenzt um Proben ab Sekunde 15.
# slot=Router-Epoch, src=v3 oder local, via=Ping auf LAN-IP des anderen Routers
# dns=lokaler G5TC-DNS-Test auf Port 5354, kernel=letzter Treffer im Kernelpuffer
# (kein neuer Vorfall, wenn sich der Zeitstempel des Treffers nicht aendert).
# Ohne vertrauliche DNS-Namen, Logtexte, MAC-Adressen und Anmeldedaten.
(
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
base=/data/g5tc-manager
dir=/data/g5tc-diag
bin=$base/g5tc-home-manager
[ "$(id -u)" = 0 ] && [ -x "$bin" ] || { echo "Nur als root auf G5TC starten."; exit 1; }
house=$(cat /data/g5tc-adblock/site 2>/dev/null)
case "$house" in
    1) gateway=192.168.8.1; peer=100.122.233.24; remote=192.168.254.1 ;;
    2) gateway=192.168.254.1; peer=100.89.213.40; remote=192.168.8.1 ;;
    *) echo "Haus unbekannt"; exit 1 ;;
esac
ip -4 addr show dev br-lan | grep -Fq "inet $gateway/" || { echo "Gateway weicht ab, Abbruch."; exit 1; }
log=$dir/watch.log
prev=$dir/watch.prev
lock=/tmp/g5tc-watch-h${house}.lock
stop=$dir/watch.stop
for f in "$dir" "$log" "$prev" "$lock" "$stop"; do
    [ ! -L "$f" ] || { echo "Unerwarteter Link $f"; exit 1; }
done
status() {
    if [ -d "$lock" ]; then echo "Haus $house: Watch-Lock vorhanden"; else echo "Haus $house: Watch aus"; fi
    if [ -f "$log" ]; then tail -n 3 "$log"; fi
}
case "${1:-start}" in
    status) status; exit 0 ;;
    stop) if [ -d "$lock" ]; then touch "$stop" || exit 1; echo "Haus $house: Stopp angefordert."; else status; fi; exit 0 ;;
    start) ;;
    *) echo "Nur start, status oder stop"; exit 1 ;;
esac
mkdir -p "$dir" && chmod 700 "$dir" || exit 1
if [ -d "$lock" ]; then status; exit 0; fi
mkdir "$lock" || exit 1
unlock() { rmdir "$lock" 2>/dev/null || :; }
trap unlock EXIT
space() {
    free_kb=$(df -k /data | awk 'END{print $(NF-2)}')
    [ "${free_kb:-0}" -ge 32768 ]
}
space || { echo "Weniger als 32 MiB frei oder /data nicht lesbar"; exit 1; }
rm -f "$stop" || exit 1
value() {
    # Some procfs sysctls stop after the very first read. Use a buffered reader.
    v=$(cat "$1" 2>/dev/null) || v=
    printf '%s' "${v:--}"
}
conntrack_stats() {
    current=$(value /proc/sys/net/netfilter/nf_conntrack_count)
    maximum=$(value /proc/sys/net/netfilter/nf_conntrack_max)
    if [ "$current" = - ]; then
        current=$(conntrack -C 2>/dev/null) || current=-
    fi
    case "$current" in ''|*[!0-9]*) current=- ;; esac
    case "$maximum" in ''|*[!0-9]*) maximum=- ;; esac
    printf '%s/%s' "$current" "$maximum"
}
procstat() {
    # /proc/comm is truncated. Find each process from /proc, no fixed PIDs.
    for p in $pids; do
        [ "$(readlink "/proc/$p/exe" 2>/dev/null | sed 's@.*/@@')" = "$1" ] || continue
        if [ "$1" = g5tc-home-manager ]; then
            tr '\000' '\n' < "/proc/$p/cmdline" 2>/dev/null | grep -qx serve || continue
        fi
        awk '/^VmRSS:/{rss=$2} /^Threads:/{threads=$2} /^VmSwap:/{sw=$2}
             END{printf "%s/%s/%s/%s",pid,rss+0,sw+0,threads+0}' pid="$p" "/proc/$p/status" 2>/dev/null
        set -- /proc/"$p"/fd/*
        printf '/%s' "$#"
        awk '{printf "/%s",$14+$15}' "/proc/$p/stat" 2>/dev/null
        return
    done
    printf '%s' '-'
}
probe() {
    if ! command -v ping >/dev/null 2>&1; then printf na
    elif ping -c 1 -W 2 "$1" >/dev/null 2>&1; then printf ok
    else printf fail; fi
}
sample() {
    now=$(date -u '+%Y-%m-%dT%H:%M:%SZ')
    read -r run dummy < /proc/uptime
    read -r l1 l5 l15 tasks dummy < /proc/loadavg
    mem=$(awk '/^MemAvailable:/{m=$2} /^SwapFree:/{s=$2} /^Slab:/{k=$2}
        END{printf "%s/%s/%s",m,s,k}' /proc/meminfo)
    ct=$(conntrack_stats)
    lan=$(value /sys/class/net/br-lan/carrier)
    net=$(awk '$1=="br-lan:"{print $3"/"$4"/"$5"/"$11"/"$12"/"$13}' /proc/net/dev)
    temp=$(value /sys/class/thermal/thermal_zone0/temp)
    ts=$(value /sys/class/net/tailscale0/ifindex)
    ports=$(netstat -lnt 2>/dev/null | awk '$NF=="LISTEN" {
        n=split($4,f,":"); p=f[n]; if(p~/^(2222|9443|9444|9445)$/ && !seen[p]++) printf "%s,",p}')
    pids=$(pidof g5tc-home-manager g5tc-home-manag AdGuardHome tailscaled 2>/dev/null)
    hm=$(procstat g5tc-home-manager)
    ag=$(procstat AdGuardHome)
    td=$(procstat tailscaled)
    cpu=$(awk '/^cpu /{printf "%.0f/%.0f",$2+$3+$4+$5+$6+$7+$8+$9,$5+$6; exit}' /proc/stat)
    wan=$(probe 1.1.1.1)
    other=$(probe "$peer")
    printf '%s house=%s slot=%s up=%s load=%s/%s tasks=%s mem=%s ct=%s lan=%s ts=%s tcp=%s HM=%s AG=%s TS=%s wan=%s peer=%s net=%s tz0=%s cpu=%s\n' \
        "$now" "$house" "$1" "${run%%.*}" "$l1" "$l5" "$tasks" "$mem" "$ct" "$lan" "$ts" "$ports" "$hm" "$ag" "$td" "$wan" "$other" "${net:--}" "$temp" "$cpu"
}
cpu_paths() {
    for z in /sys/class/thermal/thermal_zone*; do
        [ -r "$z/type" ] || continue
        IFS= read -r name < "$z/type" || continue
        case "$name" in cpuss-[0-9]*) printf '%s\n' "$z/temp" ;; esac
    done
}
cpu_max() {
    peak=-
    for sensor in $sensors; do
        val=$(cat "$sensor" 2>/dev/null) || continue
        case "$val" in ''|*[!0-9]*) continue ;; esac
        [ "$val" -ge 1000 ] && [ "$val" -le 150000 ] || continue
        if [ "$peak" = - ] || [ "$val" -gt "$peak" ]; then peak=$val; fi
    done
    printf '%s' "$peak"
}
sensors=$(cpu_paths)
dnscheck() {
    tool=/data/g5tc-adblock/dnsprobe
    if [ ! -x "$tool" ]; then printf na; return; fi
    if command -v timeout >/dev/null 2>&1; then
        if timeout 5 "$tool" "$gateway:5354" >/dev/null 2>&1; then printf ok; else printf fail; fi
        return
    fi
    # Limit only our own short-lived probe on vendor shells without timeout.
    "$tool" "$gateway:5354" </dev/null >/dev/null 2>&1 &
    child=$!
    left=5
    while kill -0 "$child" 2>/dev/null; do
        if [ "$left" -le 0 ]; then
            if [ "$(readlink "/proc/$child/exe" 2>/dev/null)" = "$tool" ]; then
                kill -KILL "$child" 2>/dev/null || :
            fi
            printf fail; return
        fi
        sleep 1
        left=$((left - 1))
    done
    if wait "$child" 2>/dev/null; then printf ok; else printf fail; fi
}
kernel_hint() {
    dmesg 2>/dev/null | awk '
        { s=tolower($0); tag=""; lines++
          if (s ~ /out of memory|oom-kill|killed process/) tag="oom"
          else if (s ~ /nf_conntrack.*full/) tag="ct_full"
          else if (s ~ /netdev watchdog|tx timeout/) tag="netdev"
          else if (s ~ /blocked for more than|soft lockup|hard lockup/) tag="lockup"
          else if (s ~ /modem.*crash|subsys.*restart.*modem/) tag="modem"
          else if (s ~ /page allocation failure/) tag="alloc"
          else if (s ~ /thermal shutdown/) tag="thermal"
          if(tag!=""){
             stamp="?"
             if (match(s,/^\[[ ]*[0-9]+[.][0-9]+\]/)) {
                 stamp=substr(s,RSTART,RLENGTH); gsub(/[^0-9.]/,"",stamp)
             }
             last=tag "@" stamp
          }
        }
        END{ if(last!="") print last; else if(lines) print "none"; else print "na" }'
}
rotate() {
    if [ -f "$log" ]; then
        bytes=$(wc -c < "$log") || return 1
        if [ "$bytes" -ge 6291456 ]; then
            mv -f "$log" "$prev" || return 1
        fi
    fi
    if [ ! -s "$log" ]; then
        echo "# G5TC-WATCH-2 house=$house slot=epoch HM/AG/TS=pid/rss_kB/swap_kB/threads/fd/cpu_ticks mem=avail/swapfree/slab_kB" > "$log" || return 1
    fi
    return 0
}
record() {
    space && rotate || return 1
    source=local
    row=
    if [ -f "$dir/latest.log" ] && [ ! -L "$dir/latest.log" ]; then
        row=$(tail -n 2 "$dir/latest.log" | awk -v h="house=$house" -v sl="slot=$1" '$2==h && $3==sl && / wan=/ && / peer=/ && / cpu=/ {line=$0} END{print line}')
    fi
    if [ -n "$row" ]; then source=v3; else row=$(sample "$1") || return 1; fi
    # The independent sender shares the executable with the serving process.
    if [ "$source" = v3 ]; then
        pids=$(pidof g5tc-home-manager g5tc-home-manag 2>/dev/null)
        real=$(procstat g5tc-home-manager)
        row=$(printf '%s\n' "$row" | sed "s@ HM=[^ ]* @ HM=$real @")
    fi
    [ -n "$sensors" ] || sensors=$(cpu_paths)
    temp=$(cpu_max)
    row=$(printf '%s\n' "$row" | sed "s@ tz0=[^ ]* @ tz0=$temp @")
    checked=$(date +%s)
    via=$(probe "$remote")
    dns=$(dnscheck)
    hint=$(kernel_hint)
    printf '%s src=%s checked=%s via=%s dns=%s kernel=%s\n' "$row" "$source" "$checked" "$via" "$dns" "$hint" >> "$log"
}
rotate || exit 1
echo "# Watch start $(date -u) house=$house version=$("$bin" version)" >> "$log" || exit 1
# One immediate readiness check, then a single measurement per UTC minute.
now_s=$(date +%s) || exit 1
slot=$((now_s / 60 * 60))
record "$slot" || exit 1
tail -n 1 "$log"
trap '' HUP
(
    trap unlock EXIT
    while [ ! -e "$stop" ]; do
        t=$(date +%s) || break
        # A clock correction must not leave the logger waiting on an old date.
        if [ "$t" -lt "$slot" ]; then
            echo "# Uhr zurueckgestellt $t" >> "$log"
            slot=$((t / 60 * 60 - 60))
        fi
        due=$((slot + 60 + 15))
        if [ "$t" -lt "$due" ]; then
            wait_s=$((due - t))
            [ "$wait_s" -le 60 ] || wait_s=60
            sleep "$wait_s" || break
            continue
        fi
        slot=$((t / 60 * 60))
        record "$slot" || break
    done
    echo "# Watch Ende $(date -u)" >> "$log"
) </dev/null >/dev/null 2>&1 &
trap - EXIT
echo "Haus $house: Watch gestartet. Ende bei Stopp, Neustart, Schreibfehler oder knappem Speicher."
)
