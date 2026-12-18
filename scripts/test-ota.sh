#!/usr/bin/env bash
# Isolated test of the worker, using a local release fixture, fake service
# and ephemeral signing identity. No external downloads or root access.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ver=$(jq -er .version release/router.json)
[[ "$ver" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
cp -r router "$tmp/src"
cp -r scripts "$tmp/scripts"
mkdir -p "$tmp"/{release,dist/ota,site/ota-stable,manager}
cd "$tmp"
# Exercise the compiled candidate on the runner architecture. Only the
# simulated updater below gets a test key and a loopback download URL.
(cd src && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../dist/ota/g5tc-home-manager .)
test "$(dist/ota/g5tc-home-manager version)" = "$ver"
printf '%s\n' "$ver" >version
sed -i 's/^ version = ".*"/ version = "0.7.0"/' src/main.go
export G5TC_SIGNING_PASSWORD
G5TC_SIGNING_PASSWORD=$(openssl rand -hex 24)
keytool -genkeypair -storetype PKCS12 -keystore test.p12 -alias g5tc-release -keyalg RSA -keysize 2048 -validity 2 -dname "CN=CI ephemeral" -storepass:env G5TC_SIGNING_PASSWORD -keypass:env G5TC_SIGNING_PASSWORD
keytool -exportcert -keystore test.p12 -alias g5tc-release -storepass:env G5TC_SIGNING_PASSWORD | openssl x509 -inform DER -pubkey -noout > src/ota-key.pem
export G5TC_SIGNING_KEY_B64
G5TC_SIGNING_KEY_B64=$(base64 -w0 test.p12)
ln -s src router
jq -n --arg version "$ver" '{version:$version,channel:"stable",notes:"CI fixture"}' >release/router.json
bash scripts/sign-router.sh
unset G5TC_SIGNING_PASSWORD G5TC_SIGNING_KEY_B64
cp dist/ota/catalog.json site/ota-stable/
cp dist/ota/g5tc-home-manager site/ota-stable/g5tc-home-manager-"$ver"
sha=$(sha256sum dist/ota/g5tc-home-manager | cut -d' ' -f1)
cat > server.py <<'PY'
from http.server import HTTPServer,SimpleHTTPRequestHandler
import os
os.chdir("site")
with HTTPServer(("127.0.0.1",0),SimpleHTTPRequestHandler) as server:
    with open("../port","w") as f: print(server.server_port,file=f)
    server.serve_forever()
PY
python3 server.py &
pid=$!
trap 'kill "$pid" || true; rm -rf "$tmp"' EXIT
for n in {1..50};do [ ! -s port ] || break; sleep .1; done
sed -i "s|/data/g5tc-manager|$tmp/manager|g" src/main.go
sed -i "s|/etc/init.d/g5tc-home-manager|$tmp/init|g; s|https://github.com/BlueDragon4251/G5TC-Management/releases/download/ota-|http://127.0.0.1:$(cat port)/ota-|g" src/ota.go
cat > init <<'INIT'
#!/bin/sh
set -eu
cd "$(dirname "$0")/manager"
if [ -x ./ota-rescue ]; then ./ota-rescue ota-recover; fi
if [ "$(./g5tc-home-manager version)" = "$(cat ../version)" ]; then
    [ ! -f fail ] || exit 1
    cat ../version > .ota-ready
fi
INIT
chmod +x init
(cd src && go build -o ../previous .)
cd manager
printf '{}' > roaming-v2.json
cp ../previous g5tc-home-manager
run_worker(){
 ./g5tc-home-manager ota-worker stable "$ver" "$sha" 3<>ota.lock
 jq -er .Phase ota-state.json
 test "$(jq -er .Phase ota-state.json)" = "$1"
 test ! -f ota-rescue
}
echo bad >>../site/ota-stable/g5tc-home-manager-"$ver"
run_worker failed
cmp g5tc-home-manager ../previous
cp ../dist/ota/g5tc-home-manager ../site/ota-stable/g5tc-home-manager-"$ver"
touch fail
run_worker rollback
cmp g5tc-home-manager ../previous
rm fail
run_worker success
cmp g5tc-home-manager ../dist/ota/g5tc-home-manager
cmp ota-previous ../previous
ln ota-previous ota-rescue
./ota-rescue ota-recover
cmp g5tc-home-manager ../previous
test ! -e ota-rescue
cmp ota-registry.bak roaming-v2.json
echo "Verified signed update, invalid image, rollback and power-loss recovery."
