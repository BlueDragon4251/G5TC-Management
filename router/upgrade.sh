#!/bin/sh
# Usage: sh upgrade.sh /path/to/g5tc-home-manager [auto|duration|epoch]
# Updates ONLY the existing companion agent; no cert/registry/DNS replacement.
set -eu
umask 077
BASE=/data/g5tc-manager
BIN=$BASE/g5tc-home-manager
SERVICE=/etc/init.d/g5tc-home-manager
MODEFILE=$BASE/lease-format
[ "$(id -u)" = 0 ] && [ "$(uname -m)" = aarch64 ] || { echo "Root ARM64 required"; exit 1; }
[ "$#" -ge 1 ] && [ "$#" -le 2 ] && [ -f "$1" ] && [ -x "$BIN" ] && [ -x "$SERVICE" ] || { echo "Existing installation and new binary required"; exit 1; }
MODE=${2:-auto}
case "$MODE" in auto|duration|epoch) ;; *) echo "Invalid lease format"; exit 1;; esac
[ ! -e "$BASE/ota-rescue" ] || { echo "OTA recovery pending"; exit 1; }
case "$(cat /data/g5tc-adblock/site)" in 1) GW=192.168.8.1;; 2) GW=192.168.254.1;; *) exit 1;; esac
STAGE=$(mktemp "$BASE/.binary.XXXXXX")
BACKUP=$(mktemp -d "$BASE/backup.XXXXXX")
HAD_MODE=0
ARMED=0
cleanup() {
 rc=$?
 trap - EXIT
 if [ "$rc" -ne 0 ] && [ "$ARMED" = 1 ]; then
  if [ -f "$BASE/roaming-v2.json" ] && [ "$("$BACKUP/g5tc-home-manager" version)" = 0.5.3 ]; then
   echo "V2 already present. Refusing automatic downgrade to stale state. Backup: $BACKUP" >&2
   rm -f "$STAGE" "$MODEFILE.new"
   exit "$rc"
  fi
  echo "Upgrade failed, restoring previous agent" >&2
  "$SERVICE" stop || true
  cp -p "$BACKUP/g5tc-home-manager" "$BIN.rollback"
  mv -f "$BIN.rollback" "$BIN"
  if [ "$HAD_MODE" = 1 ]; then cp -p "$BACKUP/lease-format" "$MODEFILE"; else rm -f "$MODEFILE"; fi
  "$SERVICE" start || true
 fi
 rm -f "$STAGE" "$MODEFILE.new"
 exit "$rc"
}
trap cleanup EXIT
cp "$1" "$STAGE"
chmod 700 "$STAGE"
[ "$("$STAGE" version)" = 0.9.0 ] || { echo "Wrong binary version"; exit 1; }
cp -p "$BIN" "$BACKUP/g5tc-home-manager"
for file in roaming.json roaming-cache.json roaming-v2.json; do
 if [ -f "$BASE/$file" ]; then cp -p "$BASE/$file" "$BACKUP/$file"; fi
done
if [ -e "$MODEFILE" ]; then cp -p "$MODEFILE" "$BACKUP/lease-format"; HAD_MODE=1; fi
printf '%s\n' "$MODE" > "$MODEFILE.new"
if ! grep -Fq '/ota-rescue ota-recover' "$SERVICE"; then
 grep -q '^start_service() {' "$SERVICE" || { echo "Unknown init script"; exit 1; }
 cp -p "$SERVICE" "$BACKUP/init"
 sed '/^start_service() {/a\
 if [ -x /data/g5tc-manager/ota-rescue ]; then /data/g5tc-manager/ota-rescue ota-recover || return 1; fi
' "$SERVICE" > "$SERVICE.ota"
 sh -n "$SERVICE.ota"
 chmod 755 "$SERVICE.ota"
 mv -f "$SERVICE.ota" "$SERVICE"
fi
ARMED=1
"$SERVICE" stop
mv -f "$STAGE" "$BIN"
mv -f "$MODEFILE.new" "$MODEFILE"
"$SERVICE" start
READY=0
for n in 1 2 3 4 5 6 7 8 9 10; do
 sleep 1
 if netstat -lntp 2>/dev/null | awk -v addr="$GW:9443" '$4==addr && /LISTEN/ && /g5tc-home-man/ {ok=1} END{exit !ok}'; then READY=1; break; fi
done
[ "$READY" = 1 ] || { echo "Listener not ready"; exit 1; }
echo "Home Manager $("$BIN" version) installed. lease-format=$MODE"
echo "Backup: $BACKUP"
echo "Existing certificate fingerprint:"
"$BIN" fingerprint
echo "Verify app and check-client IP before regular use."
ARMED=0
