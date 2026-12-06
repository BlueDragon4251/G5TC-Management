#!/bin/sh
# Physical house number, never the legacy reversed S2S site ID.
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
BASE=/data/g5tc-backup
DEST=/data/g5tc-backups
LOCK=/tmp/g5tc-backup-auto.lock
HOUSE=$(cat /data/g5tc-adblock/site)
case "$HOUSE" in 1) GW=192.168.8.1;; 2) GW=192.168.254.1;; *) exit 1;; esac
ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " || { echo "House mismatch"; exit 1; }
grep -q ' /data ext4 ' /proc/mounts || exit 1
[ -d "$DEST" ] && [ ! -L "$DEST" ] || exit 1
mkdir "$LOCK" 2>/dev/null || { echo "Backup locked"; exit 1; }
trap 'rmdir "$LOCK" 2>/dev/null || true' EXIT
trap 'exit 1' HUP INT TERM
free_kb() { df -Pk "$DEST" | awk 'END {print $4}'; }
rotate() {
    keep="$1"; shift
    [ -f "$1" ] || return 0
    while [ "$#" -gt "$keep" ]; do
        [ ! -L "$1" ] || return 1
        rm -f "$1"
        shift
    done
}
DAY=$(date +%Y%m%d)
WEEKDAY=$(date +%u)
OUTPUT="$DEST/house$HOUSE-daily-$DAY.tar.gz.age"
WEEKLY="$DEST/house$HOUSE-weekly-$DAY.tar.gz.age"
echo "Backup started: $(date)"
if [ ! -f "$OUTPUT" ]; then
    n=1
    while :; do
        [ "$(free_kb)" -ge 786432 ] || { echo "Insufficient free space"; exit 1; }
        if "$BASE/g5tc-backup" create "$BASE/recipient.txt" "$OUTPUT"; then break; fi
        [ "$n" -lt 3 ] || exit 1
        n=$((n+1))
        sleep 30
    done
    if [ "$(free_kb)" -lt 524288 ]; then
        rm -f "$OUTPUT"
        echo "Storage reserve violated"
        exit 1
    fi
else
    echo "Today's backup already exists"
fi
[ -s "$OUTPUT" ] && [ ! -L "$OUTPUT" ] || exit 1
if [ "$WEEKDAY" = 7 ] && [ ! -e "$WEEKLY" ]; then
    ln "$OUTPUT" "$WEEKLY"
fi
rotate 7 "$DEST"/house"$HOUSE"-daily-????????.tar.gz.age
rotate 4 "$DEST"/house"$HOUSE"-weekly-????????.tar.gz.age
echo "Backup completed: $(date); free KiB: $(free_kb)"
