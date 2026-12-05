# Router API (first milestone, hardware verification required)

Requires the existing G5TC Adblock v0.2 installation, both AdGuard DNS bindings on port 5354, and OpenWrt legacy iptables/ip6tables. Uses physical house numbering (1 = 192.168.8.0/24, 2 = 192.168.254.0/24), inferred from the existing adblock/site file.

Build with CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o g5tc-home-manager . from router/. Transfer binary and install.sh by your existing SSH method. Run sh install.sh /tmp/g5tc-home-manager locally on router. Does not modify DHCP, mesh, Site-to-Site, AdGuard config, or the legacy device list. Do not copy cert.pem, key.pem, admin.token or companion.json between routers. Do not expose port 9443 publicly.

The listener binds both the local LAN IP and br-lan. Self-service verifies the source IP against the router's ARP neighbor and DHCP lease. No client-supplied target IP/MAC. A native client supplies a random 256-bit bearer token; only its hash is stored for the enrolled MAC. Initial enrollment is open to local DHCP clients, not admin approval. Pin the SHA-256 leaf certificate fingerprint printed by the router (obtain via trusted SSH). Never accept an unverified fingerprint. This is a household-LAN trust model, not protection against a hostile LAN device spoofing DHCP/ARP/MAC. Private/random MAC changes require new enrollment; app reinstall after losing a token requires admin removal of the old entry. No remote or cross-site self-service.

App registrations use a dedicated hash:mac set for both IPv4 and IPv6 DNS, so changing a DHCP IP does not transfer protection to an unrelated device. Existing manual v0.2 entries remain intact and cannot be self-enrolled until manually removed from the legacy list; avoid overlapping lists. The router checks existing DNS probes before renewing active entries for 30 seconds; crashes cause new flows to fail open after expiry. Old conntrack and DNS caches can persist. App timers are in RAM and reset on reboot, while enrollment persists. No DoH, DoT or external DNS interception.

Local HTTPS API:
- GET /v1/self, POST /v1/self/enroll, /pause (Seconds 1..3600), /resume, /remove.
- GET /v1/admin, POST /v1/admin/action (MAC, Action, Seconds) for app-enrolled devices only.
- X-Home-Protect: 1 on every request; JSON on POST; Authorization: Bearer <64 hex>. Separate admin token from g5tc-home-manager admin-token; keep private. No CORS. No arbitrary commands.

To disable: /etc/init.d/g5tc-home-manager stop; /etc/init.d/g5tc-home-manager disable; ipset flush g5hp_active. Empty dedicated chains are harmless. Existing v0.2 still runs. Verify IPv4/IPv6 DNS, another unenrolled client, timed pause, agent/AdGuard failure and reboot before regular use.


## G5TC DHCP lease compatibility (0.1.1)

The first column in dnsmasq's lease file can be a duration in seconds when dnsmasq was compiled with HAVE_BROKEN_RTC (reported as `no-RTC` in --version). The manager now detects this at startup. An explicit `/data/g5tc-manager/lease-format` value of `duration` or `epoch` can override detection for vendor builds; `auto` uses detection. In duration mode the running dnsmasq daemon owns expiry/pruning; the lease file's mtime is not a renewal timestamp. Durations above one year are intentionally rejected. The original source-IP, MAC/ARP, DHCP match, local-interface and token checks remain in place. Mesh does not require disabling those checks.

For existing installations extract the ARM64 artifact and run `sh upgrade.sh ./g5tc-home-manager duration` on a G5TC confirmed to use durations, or `auto` for standard detection. The script replaces only the companion service binary and format setting, saves the old binary and rolls back if the listener fails to return. The certificate, admin token, enrolled devices, AdGuard v0.2 and Site-to-Site are unchanged. Existing app APKs need no update.

Run `/data/g5tc-manager/g5tc-home-manager check-client CLIENT_IPV4` locally as root to see the selected lease format and whether ARP and DHCP agree. This reports local device information only; do not publish output with real addresses or tokens. The diagnostic is read-only. App registrations remain subject to the existing household-LAN trust model.
