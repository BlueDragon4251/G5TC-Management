#!/bin/sh
# Run from a trusted, verified ARM64 backup bundle after the network stack is installed.
# Usage: sh install-backup.sh PUBLIC_RECIPIENT_FILE
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
SRC=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
BASE=/data/g5tc-backup
DEST=/data/g5tc-backups
[ "$(id -u)" = 0 ] && [ "$(uname -m)" = aarch64 ] && [ "$#" = 1 ]
[ -s "$1" ]
grep -q ' /data ext4 ' /proc/mounts
HOUSE=$(cat /data/g5tc-adblock/site)
case "$HOUSE" in 1) GW=192.168.8.1;; 2) GW=192.168.254.1;; *) exit 1;; esac
ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 "
for f in age g5tc-backup backup-auto.sh ensure-schedule.sh; do [ -f "$SRC/$f" ]; done
# Refuse to replace an already provisioned key.
RECIPIENT=$(cat "$1")
case "$RECIPIENT" in age1pq1*) ;; *) echo "Public hybrid recipient required"; exit 1;; esac
printf '%s\n' "$RECIPIENT" | grep -Eq '^age1pq1[0-9a-z]+$'
[ ! -L "$BASE" ] && [ ! -L "$DEST" ]
if [ -e "$BASE/recipient.txt" ]; then
    [ "$(cat "$BASE/recipient.txt")" = "$RECIPIENT" ] || { echo "Recipient differs"; exit 1; }
fi
[ -x /data/g5tc-manager/g5tc-home-manager ]
# No live service or mesh changes; no full-stack claims.
mkdir -p "$BASE" "$DEST"
chown root:root "$BASE" "$DEST"
chmod 700 "$BASE" "$DEST"
for f in age g5tc-backup backup-auto.sh ensure-schedule.sh; do
    [ ! -L "$BASE/$f" ]
    cp "$SRC/$f" "$BASE/.$f.new"
    chown root:root "$BASE/.$f.new"
    chmod 700 "$BASE/.$f.new"
    mv -f "$BASE/.$f.new" "$BASE/$f"
done
printf '%s\n' "$RECIPIENT" > "$BASE/recipient.txt.new"
chmod 600 "$BASE/recipient.txt.new"
mv -f "$BASE/recipient.txt.new" "$BASE/recipient.txt"
# First encrypted archive must succeed before scheduling.
DAY=$(date +%Y%m%d)
OUT="$DEST/house$HOUSE-baseline-$DAY.tar.gz.age"
if [ ! -e "$OUT" ]; then
    [ "$(df -Pk "$DEST" | awk 'END {print $4}')" -ge 786432 ]
    "$BASE/g5tc-backup" create "$BASE/recipient.txt" "$OUT"
fi
echo "Baseline present: $OUT"
echo "Export and verify on Windows before running ensure-schedule.sh."
echo "Boot recovery must be adapted to this physical router separately."
