#!/usr/bin/env bash
set -euo pipefail
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf '%s' "$G5TC_SIGNING_KEY_B64" | base64 -d > "$work/key.p12"
unset G5TC_SIGNING_KEY_B64
file=dist/ota/g5tc-home-manager
version=$(jq -er '.version' release/router.json)
channel=$(jq -er '.channel' release/router.json)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && "$channel" =~ ^(stable|beta|development)$ ]]
test "$(wc -c <"$file")" -lt 16777216
jq -ce --arg hash "$(sha256sum "$file" | cut -d' ' -f1)" --argjson bytes "$(wc -c <"$file")" \
 '{Product:"g5tc-linux-arm64",Schema:2,Channel:.channel,Version:.version,Notes:.notes,SHA256:$hash,Size:$bytes}' release/router.json > "$work/manifest"
java scripts/SignRouter.java "$work/key.p12" "$work/manifest" dist/ota/catalog.json
