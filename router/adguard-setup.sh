#!/bin/sh
# Interactive local root setup. No AdGuard password in argv or command history.
set -eu
[ "$(id -u)" = 0 ] || { echo "Root required"; exit 1; }
[ -t 0 ] || { echo "Run interactively over trusted SSH"; exit 1; }
umask 077
state=$(stty -g)
trap 'stty "$state" 2>/dev/null || true' EXIT
trap 'exit 1' HUP INT TERM
printf 'AdGuard Web-UI username: '
IFS= read -r user
printf 'AdGuard Web-UI password: '
stty -echo
IFS= read -r pass
stty "$state"
printf '\n'
if [ -z "$user" ] && [ -z "$pass" ]; then
 printf 'Use no authentication only if the existing loopback API already permits it? [y/N] '
 IFS= read -r confirm
 [ "$confirm" = y ] || exit 1
fi
printf '%s\n%s\n' "$user" "$pass" | /data/g5tc-manager/g5tc-home-manager adguard-config
unset user pass
