#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || { echo "Root required"; exit 1; }
[ -t 0 ] || { echo "Run interactively over trusted SSH"; exit 1; }
umask 077
state=$(stty -g)
trap 'stty "$state" 2>/dev/null || true' EXIT
trap 'exit 1' HUP INT TERM
printf '%s\n' 'ACME terms: https://letsencrypt.org/repository/'
printf 'Accept the current CA terms and authorize DNS-01 using your Dynu API key? [y/N] '
IFS= read -r answer
[ "$answer" = y ] || exit 1
printf 'ACME contact email: '
IFS= read -r email
printf 'Dynu API key (not Client ID or OAuth secret): '
stty -echo
IFS= read -r key
stty "$state"
printf '\n'
printf '%s\n%s\n' "$email" "$key" | /data/g5tc-manager/g5tc-home-manager web-acme-config
unset email key
echo "Next: g5tc-home-manager web-acme-test; then web-acme-enable."
