#!/bin/sh
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
BASE=/data/g5tc-backup
ENTRY='30 4 * * * /data/g5tc-backup/backup-auto.sh > /tmp/g5tc-backup-auto.log 2>&1'
TMP=$(mktemp /tmp/g5tc-schedule.XXXXXX)
trap 'rm -f "$TMP"' EXIT
[ -x "$BASE/backup-auto.sh" ] && [ -x "$BASE/g5tc-backup" ] && [ -s "$BASE/recipient.txt" ]
# Never replace a vendor crontab we cannot read.
crontab -l > "$TMP"
if grep -Fxq "$ENTRY" "$TMP"; then
    [ "$(grep -Fxc "$ENTRY" "$TMP")" -eq 1 ] || exit 1
    echo "Backup schedule verified"
elif grep -Fq "$BASE/backup-auto.sh" "$TMP"; then
    echo "Conflicting backup schedule"; exit 1
else
    printf '\n%s\n' "$ENTRY" >> "$TMP"
    crontab "$TMP"
    echo "Backup schedule restored"
fi
if ! pidof crond >/dev/null 2>&1; then
    /etc/init.d/cron enabled
    /etc/init.d/cron start
fi
pidof crond >/dev/null
