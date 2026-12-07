#!/bin/sh
# Native AdGuard first-run API, loopback only. No vendor DNS/DHCP changes.
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
AG=/data/adguardhome
CFG=$AG/AdGuardHome.yaml
D=/data/g5tc-deploy
[ "$(id -u)" = 0 ] && [ "$#" = 2 ] && [ -t 0 ]
GW=$1
V6=$2
case "$GW" in 192.168.8.1|192.168.254.1) ;; *) exit 1;; esac
case "$V6" in fe80:*) ;; *) exit 1;; esac
case "$V6" in *[!0-9a-f:]*) exit 1;; esac
[ ! -e "$CFG" ] && ! pidof AdGuardHome >/dev/null 2>&1 || { echo "Existing AdGuard installation, refusing first-run"; exit 1; }
[ -x "$AG/AdGuardHome" ] && [ ! -e "$D/adguard-first-run" ]
# No wildcard web listener is acceptable, even during the wizard.
if netstat -lnt | awk '$4~/[:.]3000$/&&/LISTEN/{found=1} END{exit !found}'; then
    echo "TCP 3000 already occupied"; exit 1
fi
printf 'New AdGuard username (letters, digits, dot, underscore or dash): '
IFS= read -r USER
printf '%s\n' "$USER" | grep -Eq '^[A-Za-z0-9._-]{1,48}$'
printf 'New AdGuard password (8-64 characters; letters, digits, ._~!@#%%+=-): '
TTY=$(stty -g)
stty -echo
trap 'stty "$TTY" 2>/dev/null || :' EXIT
IFS= read -r PASS
stty "$TTY"
printf '\n'
printf '%s\n' "$PASS" | grep -Eq '^[A-Za-z0-9._~!@#%+=-]{8,64}
WORK=$(mktemp -d "$D/.adguard-first.XXXXXX")
PID=
cleanup() {
    stty "$TTY" 2>/dev/null || :
    if [ -n "$PID" ]; then kill "$PID" 2>/dev/null || :; wait "$PID" 2>/dev/null || :; fi
    rm -rf "$WORK"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
printf '{"web":{"ip":"127.0.0.1","port":3000},"dns":{"ip":"%s","port":5354},"username":"%s","password":"%s"}\n' "$GW" "$USER" "$PASS" > "$WORK/config.json"
"$AG/AdGuardHome" --work-dir "$AG" --config "$CFG" --web-addr 127.0.0.1:3000 > "$WORK/adguard.log" 2>&1 &
PID=$!
i=0
while [ "$i" -lt 30 ]; do
    kill -0 "$PID" 2>/dev/null || { echo "AdGuard first-run stopped"; exit 1; }
    if netstat -lnt | awk '$4~/[:.]3000$/&&/LISTEN/&&$4!="127.0.0.1:3000"{bad=1} END{exit !bad}'; then
        echo "Unexpected non-loopback listener"; exit 1
    fi
    if curl --noproxy '*' -fsS --connect-timeout 2 --max-time 3 http://127.0.0.1:3000/control/install/get_addresses >/dev/null 2>&1; then break; fi
    i=$((i+1)); sleep 1
done
[ "$i" -lt 30 ] || { echo "AdGuard setup API not ready"; exit 1; }
curl --noproxy '*' -fsS --connect-timeout 3 --max-time 40 -H 'Content-Type: application/json' --data-binary @"$WORK/config.json" http://127.0.0.1:3000/control/install/configure > "$WORK/result"
i=0
while [ ! -s "$CFG" ] && [ "$i" -lt 20 ]; do i=$((i+1)); sleep 1; done
[ -s "$CFG" ] || { echo "AdGuard config not generated"; exit 1; }
kill "$PID" 2>/dev/null || :
wait "$PID" 2>/dev/null || :
PID=
# AdGuard owns the config format. Modify only its DNS bind list while stopped.
# Reject unexpected generated format rather than replacing other sections.
awk -v gw="$GW" -v v6="$V6" '
/^dns:[[:space:]]*$/ { in_dns=1; print; next }
/^[^[:space:]]/ { in_dns=0 }
in_dns && /^  bind_hosts:[[:space:]]*$/ {
  if (++n!=1) exit 2
  print "  bind_hosts:"
  print "    - " gw
  print "    - " v6
  skip=1; next
}
skip && /^[[:space:]]+-[[:space:]]/ { next }
{ skip=0; print }
END { if(n!=1) exit 3 }
' "$CFG" > "$WORK/dual.yaml"
# Reject accidental wildcard or missing target bindings.
grep -Fxq "    - $GW" "$WORK/dual.yaml"
grep -Fxq "    - $V6" "$WORK/dual.yaml"
cp "$WORK/dual.yaml" "$CFG.new"
chmod 600 "$CFG.new"
mv "$CFG.new" "$CFG"
# Only a status marker; credentials remain in AdGuard's bcrypt config.
touch "$D/adguard-first-run"
echo "Fresh AdGuard config generated. Use the same credentials when Home Manager asks for its local AdGuard access."
 || { echo 'Invalid password: use 8-64 supported characters' >&2; exit 1; }
WORK=$(mktemp -d "$D/.adguard-first.XXXXXX")
PID=
cleanup() {
    stty "$TTY" 2>/dev/null || :
    if [ -n "$PID" ]; then kill "$PID" 2>/dev/null || :; wait "$PID" 2>/dev/null || :; fi
    rm -rf "$WORK"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
printf '{"web":{"ip":"127.0.0.1","port":3000},"dns":{"ip":"%s","port":5354},"username":"%s","password":"%s"}\n' "$GW" "$USER" "$PASS" > "$WORK/config.json"
"$AG/AdGuardHome" --work-dir "$AG" --config "$CFG" --web-addr 127.0.0.1:3000 > "$WORK/adguard.log" 2>&1 &
PID=$!
i=0
while [ "$i" -lt 30 ]; do
    kill -0 "$PID" 2>/dev/null || { echo "AdGuard first-run stopped"; exit 1; }
    if netstat -lnt | awk '$4~/[:.]3000$/&&/LISTEN/&&$4!="127.0.0.1:3000"{bad=1} END{exit !bad}'; then
        echo "Unexpected non-loopback listener"; exit 1
    fi
    if curl --noproxy '*' -fsS --connect-timeout 2 --max-time 3 http://127.0.0.1:3000/control/install/get_addresses >/dev/null 2>&1; then break; fi
    i=$((i+1)); sleep 1
done
[ "$i" -lt 30 ] || { echo "AdGuard setup API not ready"; exit 1; }
curl --noproxy '*' -fsS --connect-timeout 3 --max-time 40 -H 'Content-Type: application/json' --data-binary @"$WORK/config.json" http://127.0.0.1:3000/control/install/configure > "$WORK/result"
i=0
while [ ! -s "$CFG" ] && [ "$i" -lt 20 ]; do i=$((i+1)); sleep 1; done
[ -s "$CFG" ] || { echo "AdGuard config not generated"; exit 1; }
kill "$PID" 2>/dev/null || :
wait "$PID" 2>/dev/null || :
PID=
# AdGuard owns the config format. Modify only its DNS bind list while stopped.
# Reject unexpected generated format rather than replacing other sections.
awk -v gw="$GW" -v v6="$V6" '
/^dns:[[:space:]]*$/ { in_dns=1; print; next }
/^[^[:space:]]/ { in_dns=0 }
in_dns && /^  bind_hosts:[[:space:]]*$/ {
  if (++n!=1) exit 2
  print "  bind_hosts:"
  print "    - " gw
  print "    - " v6
  skip=1; next
}
skip && /^[[:space:]]+-[[:space:]]/ { next }
{ skip=0; print }
END { if(n!=1) exit 3 }
' "$CFG" > "$WORK/dual.yaml"
# Reject accidental wildcard or missing target bindings.
grep -Fxq "    - $GW" "$WORK/dual.yaml"
grep -Fxq "    - $V6" "$WORK/dual.yaml"
cp "$WORK/dual.yaml" "$CFG.new"
chmod 600 "$CFG.new"
mv "$CFG.new" "$CFG"
# Only a status marker; credentials remain in AdGuard's bcrypt config.
touch "$D/adguard-first-run"
echo "Fresh AdGuard config generated. Use the same credentials when Home Manager asks for its local AdGuard access."
