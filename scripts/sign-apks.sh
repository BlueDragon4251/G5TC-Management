#!/usr/bin/env bash
# Sign ONLY already-built release APKs. Do not generate or fall back to a debug key.
set -euo pipefail
umask 077
: "${G5TC_SIGNING_KEY_B64:?Missing signing key}"
: "${G5TC_SIGNING_PASSWORD:?Missing signing password}"
: "${G5TC_SIGNING_CERT_SHA256:?Missing pinned signing certificate digest}"
: "${ANDROID_HOME:?Missing Android SDK}"
expected="$(printf '%s' "$G5TC_SIGNING_CERT_SHA256" | tr -d '[:space:]:' | tr '[:upper:]' '[:lower:]')"
[[ "$expected" =~ ^[0-9a-f]{64}$ ]] || { echo "Invalid expected signer fingerprint" >&2; exit 1; }
tools="$ANDROID_HOME/build-tools/35.0.0"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
printf '%s' "$G5TC_SIGNING_KEY_B64" | base64 --decode > "$work/key.p12"
unset G5TC_SIGNING_KEY_B64
mkdir -p dist/release
for app in HomeProtect G5TC-Master; do
    input="dist/unsigned/$app-unsigned.apk"
    output="dist/release/$app-release.apk"
    [[ -s "$input" ]]
    "$tools/zipalign" -P 16 -f 4 "$input" "$work/$app-aligned.apk"
    "$tools/apksigner" sign --ks "$work/key.p12" --ks-type PKCS12 \
        --ks-key-alias g5tc-release --ks-pass env:G5TC_SIGNING_PASSWORD \
        --key-pass env:G5TC_SIGNING_PASSWORD --out "$output" "$work/$app-aligned.apk"
    "$tools/zipalign" -c -P 16 4 "$output"
    verified="$("$tools/apksigner" verify --verbose --print-certs "$output")"
    actual="$(printf '%s\n' "$verified" | awk -F': ' '/^Signer #1 certificate SHA-256 digest:/{print tolower($2)}')"
    [[ "$actual" == "$expected" ]] || { echo "Unexpected signer for $app" >&2; exit 1; }
    printf '%s\n' "$verified" | grep -q '^Number of signers: 1$'
    badging="$("$tools/aapt" dump badging "$output")"
    if grep -q '^application-debuggable' <<<"$badging"; then
        echo "Refusing debuggable APK: $app" >&2; exit 1
    fi
    echo "$app: release signature verified ($actual)"
done
unset G5TC_SIGNING_PASSWORD
(cd dist/release && sha256sum *.apk > SHA256SUMS)
printf '%s\n' "$expected" > dist/release/SIGNER-SHA256
