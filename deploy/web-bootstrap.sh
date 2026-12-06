#!/bin/sh
# First independent certificate, only after explicit DNS-01 authorization.
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
[ "$(id -u)" = 0 ] && [ "$#" = 1 ] && [ -t 0 ]
HOST=$1
printf '%s\n' "$HOST" | grep -Eq '^[a-z0-9][a-z0-9.-]+[a-z0-9]$'
BASE=/data/g5tc-manager
ACME=$BASE/acme
HM=$BASE/g5tc-home-manager
[ -x "$ACME/lego" ] && [ -x "$HM" ]
[ ! -e "$BASE/web-cert.pem" ] && [ ! -e "$BASE/web-key.pem" ] || { echo "Existing initial pair, review before proceeding"; exit 1; }
mkdir -p "$ACME"; chmod 700 "$ACME"
printf '%s\n' 'ACME terms: https://letsencrypt.org/repository/'
printf 'Authorize staging and one production DNS-01 issuance for %s; confirm no simultaneous challenge on the other router [y/N]: ' "$HOST"
IFS= read -r ANSWER; [ "$ANSWER" = y ]
printf 'ACME contact email: '; IFS= read -r EMAIL
printf '%s\n' "$EMAIL" | grep -Eq '^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$'
TTY=$(stty -g)
WORK=$(mktemp -d "$ACME/.initial.XXXXXX")
trap 'stty "$TTY" 2>/dev/null || :; rm -rf "$WORK"' EXIT
trap 'exit 1' HUP INT TERM
printf 'Dynu API key: '; stty -echo; IFS= read -r KEY; stty "$TTY"; printf '\n'
[ -n "$KEY" ] && [ "$(printf '%s' "$KEY" | wc -c)" -le 512 ]
printf '%s' "$KEY" > "$WORK/dynu.key"
issue() {
    STORE=$1
    DIRECTORY=$2
    env -i PATH="$PATH" HOME="$ACME" DYNU_API_KEY_FILE="$WORK/dynu.key" DYNU_PROPAGATION_TIMEOUT=300 \
      "$ACME/lego" run --path "$STORE" --server "$DIRECTORY" --email "$EMAIL" --accept-tos \
      --domains "$HOST" --dns dynu --key-type RSA2048 --renew-days 30 \
      --dns.resolvers 1.1.1.1:53 --dns.resolvers 8.8.8.8:53 \
      > "$ACME/initial-lego.log" 2>&1
}
# Preserve a successfully issued production pair if a later installer step fails.
CERT="$ACME/production/certificates/$HOST.crt"
PKEY="$ACME/production/certificates/$HOST.key"
if [ ! -s "$CERT" ] || [ ! -s "$PKEY" ]; then
    issue "$WORK/staging" https://acme-staging-v02.api.letsencrypt.org/directory || { echo "ACME staging failed (private initial-lego.log)"; exit 1; }
    issue "$ACME/production" https://acme-v02.api.letsencrypt.org/directory || { echo "ACME production failed (private initial-lego.log)"; exit 1; }
fi
[ -s "$CERT" ] && [ -s "$PKEY" ]
cp "$CERT" "$BASE/web-cert.pem.new"; chmod 600 "$BASE/web-cert.pem.new"
cp "$PKEY" "$BASE/web-key.pem.new"; chmod 600 "$BASE/web-key.pem.new"
mv "$BASE/web-cert.pem.new" "$BASE/web-cert.pem"
mv "$BASE/web-key.pem.new" "$BASE/web-key.pem"
"$HM" web-config "$HOST" standard-https
printf '%s\n%s\n' "$EMAIL" "$KEY" | "$HM" web-acme-config
unset KEY
echo "Initial certificate installed. Manager staging verification remains required before enabling renewal."
