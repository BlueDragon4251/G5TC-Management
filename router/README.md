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


## Shared household registry and Master management (0.2.0)

Standalone installations behave as before until paired. The first paired deployment uses physical House 2 as the authoritative registry. Existing Companion registrations on House 2 are migrated by token hash and MAC; House 1 must not have conflicting standalone registrations. Existing manual Adblock v0.2 IP registrations remain independent. Do not copy router certificates, tokens, or registries between sites.

Pairing is an owner-only bootstrap via root SSH on both routers after native Tailscale, S2S script (paused), Adblock v0.2 and this agent are installed. Generate a dedicated shared key once with `g5tc-home-manager peer-keygen` and keep it private. Supply JSON on stdin to `g5tc-home-manager peer-config` with fields LocalIP, PeerIP (the two routers' Tailscale IPv4 addresses), PeerPin (the other router's SHA256 TLS fingerprint, verified via SSH), SharedKey (same random key on both). The command verifies the local Tailscale IP and refuses overwriting a different trust configuration. Restart the agent on each router. Only the exact peer's Tailscale IP can access the separately bound TCP 9444 service, with pinned TLS, expected LAN-IP certificate identity and a separate bearer secret. No WAN listener; do not make a public port forward. Tailnet policy must permit router-to-router TCP 9444. The agent adds only a peer-specific rule inside G5S2S_IN, and restores it after policy reload. The original S2S INPUT/FORWARD hooks must remain first. Subnet routing is not enabled automatically.

The shared registry uses one app token hash as identity, with separate physical-site MAC bindings. A verified visit with the existing token automatically attaches the local MAC. Identical MACs can be recognized by local DHCP without opening the app; different randomized MACs need the first authenticated visit. Global pause/resume/removal is committed at House 2; House 1 refreshes the cached registry. House 1 continues filtering cached local registrations during a peer outage, but mutations requiring the authority return an error. A successful removal on House 2 cannot affect a disconnected House 1 until it reconnects. Pauses expire at the stored absolute Unix time (routers must have correct clocks). Master location is recent verified API/ARP observation, not GPS; after restart or absent recent traffic it is unknown. A DHCP lease alone is not proof of presence. Do not downgrade to the old standalone agent after enabling the shared registry: the old registry file is retained only for backup, not maintained as the authority.

Master endpoints GET /v1/admin/fleet and POST /v1/admin/manage use the current local router's admin token. Once both routers are explicitly paired, they delegate allowlisted admin operations to the authenticated peer, even with Site-to-Site paused. This grants administrative trust between both owner-controlled routers. Supported: local/partner status, registered devices and last-seen data, manual Adblock v0.2 device list (add/remove/pause/resume/MAC mapping), S2S status and local exclusion add/remove, pause and explicitly confirmed enable. S2S enable requires both peer policies available and early hooks verified; route approvals and actual bidirectional testing are still separate. The old script uses reversed site IDs; the API validates its physical LAN mapping. The initial implementation is IPv4 S2S only. No unrestricted shell or firmware/configuration writes. Remote admin from outside both LANs is not enabled yet. Router/APK pairing must be tested on both physical sites.

Peer refresh runs independently of the DNS health loop; registry read locks are not held during network requests. The Master refreshes its fleet periodically while visible. Presence is a recent observation, not guaranteed live device tracking.


## Opt-in Master access over Tailscale (0.2.1)

TCP 9445 is a separate, disabled-by-default Master-only TLS listener bound to the exact router Tailscale IPv4 and tailscale0. It accepts only GET /v1/admin/fleet and POST /v1/admin/manage, with an explicit client IPv4 allowlist, original admin token and pinned certificate. LAN 9443 and peer 9444 remain separate. On the router run `g5tc-home-manager remote-admin-config PHONE_TAILSCALE_IPV4` (up to 16 exact client IPs), then `/etc/init.d/g5tc-home-manager restart`. Verify `g5tc-home-manager remote-admin-status`, `netstat -lntp | grep 9445`, `iptables -S G5RM_IN` and the S2S status. Tailnet ACLs must permit the specific administrator device to TCP 9445. No WAN or forwarding changes. The port-specific INPUT hook and dedicated chain are reconciled after firewall reloads. Disable via `g5tc-home-manager remote-admin-disable` and restart. Config removal rejects new requests immediately; in-progress actions may finish. Existing admin token, TLS certificate, DNS and registry are unchanged. Physical VPN test and firewall reload/reboot validation are required. Do not expose this port publicly.


## Remote administration reliability (0.2.2)

S2S script actions restore the existing exact Master TCP 9445 allowlist hook immediately under the management lock before returning, including when a script returns an error. Previously the periodic reconciler could leave a gap after a legacy firewall rebuild. The periodic repair remains enabled. No changes to the S2S forwarding policy, certificate, remote allowlist or DNS registrations. Real firewall rebuild and mobile-network tests remain necessary.


## AdGuard management (0.3.0)

The Master DNS section uses the authenticated LAN or Tailscale admin API and, for the other router, the existing paired peer channel. Only fixed AdGuard endpoints are called at http://127.0.0.1:3000/control; no redirects, proxy, shell, arbitrary URL fetches or service restart. Install with upgrade.sh, then execute the bundled `sh adguard-setup.sh` interactively as root via trusted SSH. Enter the existing AdGuard Web UI credentials locally (password echo disabled). This stores the credentials in /data/g5tc-manager/adguard-admin.json, mode 0600 under the root-only directory. This is a local plaintext service credential; keep backups private. The setup validates the live filtering API before saving. No credentials enter the APK or partner protocol. Use `g5tc-home-manager adguard-status` to verify, or `adguard-disable` to remove only this management credential. No restart needed for credential setup. The original loopback UI, AdGuard config and filtering path remain unchanged.

Reads: existing configured-period statistics, 40 query-log entries per page with search, block/allow lists, custom rules and selected non-secret DNS settings. Writes: toggle/remove existing lists by validated ID, add a fixed catalog entry, refresh lists without forcing, save rules with revision check or append a validated domain rule. No DNS upstream, DHCP, protection-wide switch, log deletion, file path or arbitrary URL management yet. Query data is returned only to an authorized Master and not stored by the Android app. Edits apply to the selected house's AdGuard instance, not to the opt-in registry. Rule revision checking protects against already-observed concurrent changes but cannot make AdGuard's upstream API an atomic CAS. Do not edit the same rules concurrently in the original UI. The official API is documented at https://github.com/AdguardTeam/AdGuardHome/blob/master/openapi/openapi.yaml. Mock API tests do not substitute for testing the installed AdGuard version.


## Custom filter sources (0.3.1)

Master 0.6.1 accepts a name, public HTTPS Git source and block/allow list selection. Supported sources are GitHub raw (normal GitHub blob links are converted), GitLab raw, Codeberg raw and jsDelivr /gh/. AdGuard downloads and updates these lists normally. The existing catalog remains. Arbitrary hostnames, URL credentials, custom ports, local files and query strings are rejected deliberately: AdGuard is responsible for redirects and subsequent refreshes and is not an SSRF-safe general URL proxy. Other custom sources can still be managed directly in the existing authenticated AdGuard UI. Only use sources you trust; a malicious list can affect DNS for opted-in clients.


## Home Protect Web (0.4.0, opt-in)

The embedded, dependency-free browser companion works in iOS/iPadOS Safari, desktop browsers and installable web apps. It uses exactly the existing self-service registry and router-side pause timer. No admin, peer or remote VPN routes are exposed. A separate HTTPS listener on local LAN TCP 9446 is disabled by default. Existing native TLS pins, ports, filtering, Tailscale, and firewall/DHCP settings are unchanged. Only direct LAN IPv4 DHCP/ARP-verified clients can invoke the browser self API; same-origin requests and a Secure HttpOnly host-only cookie are required. No cloud, CDN, or persistent query log. If browser data is deleted or a different browser/native app owns the same MAC, an administrator must remove the old registration before re-enrollment; no silent takeover.

### Provision trusted HTTPS and one hostname

Choose a hostname under a domain you control, e.g. protect.example.com (example only). Both houses must resolve that exact hostname to their own LAN gateway via local DNS (House 1: 192.168.8.1; House 2: 192.168.254.1). Do not publish a public router address or forward port 9446. Use a publicly trusted certificate issued for the hostname via ACME DNS-01, or a separately trusted private CA if you accept the per-device trust setup. Public certificates require domain DNS control and renewal; no public HTTP server is necessary. A distinct TLS certificate and private key per router may use the same hostname. Do not copy or replace the existing native cert.pem/key.pem. Provision the web full chain and key via trusted SSH as root at /data/g5tc-manager/web-cert.pem and /data/g5tc-manager/web-key.pem; chmod 600 on the private key, do not paste it in chat or commit it. The browser must trust the chain. Configure with g5tc-home-manager web-config YOUR_HOSTNAME, verify web-status, then restart g5tc-home-manager. The CLI validates hostname, dates and key pair, not browser trust. Restart after certificate renewal. Verify netstat -lnt and browser access with no TLS warning. No automatic DNS modifications: inspect the vendor dnsmasq configuration before adding the single local hostname override. Test filtered and unfiltered clients resolve the correct local gateway; external/secure DNS overrides may require adjustment for the local hostname. The portal remains disabled without configuration. To disable, use web-disable and restart; existing device registrations stay intact.

Use the same HTTPS URL including port on both routers. The browser cookie is the shared identity for that browser installation, independent of the Android app identity. Install the web app before enrollment on iOS; browser/PWA storage isolation varies. After router federation is established, the first visit with a different randomized MAC in the second house binds that MAC automatically. Until that first visit, or after browser cookies are lost, roaming cannot be guaranteed. Known registered MACs remain filtered without the web app running. No iOS background execution or VPN app is required. Test Safari Add to Home Screen and Windows Edge/Chrome install in both homes. PWA offline mode is intentionally absent so stale controls cannot pretend to change DNS.


## Optional standard HTTPS origin (0.4.1)

`web-config FQDN standard-https` enables the canonical browser origin https://FQDN without a port, while the actual service remains bound to the existing LAN gateway and TCP 9446. The Host and Origin checks match standard HTTPS and still deny other origins. The old explicit 9446 mode remains the default. This command does NOT create addresses, redirect rules, DNS entries or modify firewall configuration. A separate verified LAN-only virtual IP, exact destination-specific TCP 443 DNAT, fail-closed INPUT protection, and local DNS override are required before advertising the new address. Never take over the vendor's existing wildcard 443 socket. Verify a proposed virtual IP is outside DHCP reservations and not used by a static client. Test original gateway HTTPS, DHCP, remote SSH, both DNS paths, firewall reload and reboot before making network changes persistent. Do not expose a Master web UI or public router port.


## Optional autonomous ACME renewal (0.4.2)

The existing Home Manager process checks the active web certificate hourly after a two-minute startup delay. It begins renewal at 30 days remaining, at most one production attempt in 12 hours (persisted before the attempt). No cron, computer, public port, firewall or router restart is needed for routine renewals. Install official lego 5.8.1 Linux ARM64 at /data/g5tc-manager/acme/lego (0700) after verifying the upstream release digest; the tool requires a working system CA store, accurate clock and internet/DNS. Configure locally with bundled web-acme-setup.sh using the Dynu API key, NOT the OAuth client ID/secret. Dynu's account-wide API key permits DNS changes; store it only under root-protected /data/g5tc-manager/acme, do not share the secret or back up this directory to an untrusted destination. Review the current CA terms before accepting. Run web-acme-test against the separate Let's Encrypt staging endpoint. Only after a successful test run web-acme-enable. Run web-acme-status and web-acme-run to inspect/test scheduling. No new production order is placed while the current certificate has more than 30 days remaining. A real production renewal remains to be verified when due.

Production certificate and matching private key are verified against the router trust store and exact hostname, and must expire later than the current certificate. The combined pair is atomically installed as web-live.pem, mode 0600; the previous combined pair is saved as web-live.previous.pem and original web-cert.pem/web-key.pem remain unchanged. New TLS handshakes pick up the committed certificate without interrupting other services. Staging output is never deployed. If validation fails, the current certificate stays untouched. Private diagnostic log: acme/last-lego.log. Disable future renewal with web-acme-disable. Check web-status and web-acme-status periodically; no notification delivery is configured yet. If the certificate expires during a long offline period, the portal may be unavailable until renewal and existing web network recovery succeed. Future House 1 must be provisioned independently (same hostname, separate key and account); coordinate issuance to avoid simultaneous DNS challenges. Never copy the account-wide API key to GitHub or app clients.

## General Wake-on-LAN (0.5.0)

Master administrators can save named MAC addresses per physical house, including offline devices. DHCP leases are only candidates, not evidence of WOL support. The existing authenticated LAN/Tailscale manage endpoint accepts `wol-add` (House, MAC, Name), `wol-remove` (House, MAC), and `wol-wake` (House, MAC, Confirm=true). Only saved unicast MACs can be woken. The destination router sends one 102-byte magic packet via UDP/9 to its own /24 broadcast, bound to br-lan, with a two-second per-router send limit. Peer forwarding uses existing pinned TLS; no new listener or WAN port. Success means sent, not booted. The local wol-devices.json is captured by the existing encrypted backup tree. The new fleet-wol operation falls back to legacy fleet for old peers; update both routers before relying on WOL across sites. Actual Ethernet, mesh delivery, firmware and sleep-state support require physical tests.

## Device names and optional Tailscale DNS

DHCP hostnames are read-only display hints. Master aliases are stored locally on the Android device, keyed by stable Companion ID when available or site/MAC otherwise. WOL names in the router registry remain shared labels.

Tailscale DNS is disabled by default. In Master > DNS, authorize individual Tailscale IPv4 client addresses on each router. The dedicated G5TD_NAT and G5TD_IN chains redirect only authorized tailnet DNS (UDP/TCP 53) addressed to the router's Tailscale IPv4 to the existing local AdGuard gateway:5354; LAN DNS, WAN and exit-node settings remain unchanged. The source IP is preserved. The input chain rejects unauthorized or direct requests to 5354 over Tailscale. Configuration is backed up under data/g5tc-manager/taildns.json. Reconciliation restores rules after S2S updates. Real firmware tests must verify iptables-restore, UDP/TCP, DNS filtering, revocation and no LAN impact. Before changing global nameservers in Tailscale, authorize and test every client that accepts tailnet DNS, or opt out those clients. Both nameservers may be used in any order; use matching filter policies. Do not select Override DNS until both paths are tested. This is DNS filtering, not a second Android VPN. Home Protect's existing local pause controls do not control remote DNS.

## DNS query display (0.5.2)

The Android 0.7.1 query screen works with this router build. Update the router
that serves the log. AdGuard Home question.name takes precedence over the
older question.host field. Client addresses are passed through as recorded.

The default overview groups repeated successful A checks from this router's
two configured DNS addresses in the newest 240 records. It retains a sample
per address and domain. A matching group has two queries from each address
within a second. Searching for an IP or domain returns individual records.
This is a display heuristic only. The raw log and statistics are unchanged.

For a routing check, run nslookup example.org against the LAN gateway on a
protected device and search the query log for example.org. Only requests
handled by this instance appear. Private DNS, other upstream resolvers, and
unprotected clients may bypass this instance.

## Tailscale listener recovery (0.5.1)

Peer and remote Master sockets retain their SO_BINDTODEVICE restriction. Each listener records the interface index and checks that tailscale0 is still up with its configured IPv4 and original index. A changed binding closes only the affected HTTPS server and reopens it when the configured interface/address is available. Peer checks run every 5 seconds; remote Master checks every 10 seconds. Changed configured identities are not trusted automatically. No router reboot, firewall widening or automatic re-pairing is performed. Unit tests cover the binding decision; physical TUN recreation and reconnection must still be verified.

## Home Manager 0.5.3

This combined build includes both the Tailscale listener recovery and the DNS query log changes. Upgrade each physical site separately with its existing lease format. A direct upgrade from 0.5.0, 0.5.1 or 0.5.2 is supported.

## 0.6.0 – offline device registry and House 1 diagnostics

Upgrade physical House 2 (192.168.254.1) first. It serves the old registry until
House 1 (192.168.8.1) requests the first v2 snapshot. Upgrade House 1 next.
Run /data/g5tc-manager/g5tc-home-manager sync-status on each router after the
first exchange. Check the same digest on both during a quiet interval. Digest
equality only compares saved state. Do not paste credentials or registry files.

After bootstrap both paired routers have a separate, atomically replaced
/data/g5tc-manager/roaming-v2.json (mode 0600). It holds token hashes and site
bindings. No database server is needed. The previous registry/cache is left
untouched after cutover and is stale. Never run an older binary against that
stale snapshot, copy another site's disk file, or delete one side to resolve a
conflict. Back up the current v2 files locally before service maintenance.
An old-only House 1 must not reconnect after cutover. A disconnected House 1
before first sync retains v1 filtering but cannot accept shared writes yet.

House 1 initiates a paired TLS exchange about every 10 s. Normal polls compare
digests. Changes travel both ways. Local enroll/visit, pause/resume and removal
commit to the local replica without waiting for the network. A pause keeps its
original Unix expiry even while offline. Each site versions only its own MAC.
A removal beats changes to the old registration. Re-enrollment after observing
the removal creates a new generation. Concurrent resume beats pause and the
earlier pause expiry wins a tie. Invalid bindings, ambiguous owners and oversized
states fail closed. Limits are 254 live entries, 1024 total including removal
markers, and 160 KiB serialized state. Conflicts above these limits need manual
reconciliation. While disconnected the other site cannot know about a removal.
Global registrations missing locally are shown without a presence claim when
the other router is unavailable. LAN presence, per-router DNS settings, logs,
DHCP, routes, WOL, credentials, admin pairings and hardware actions stay local.
Network commands for an offline router are never replayed.

House 1 only: run g5tc-home-manager diag-enable after both upgrades. This sets
a persistent sender flag. The running manager starts the separate Watch shell
and forwarding process, including after a normal boot. Existing V3 is reused
until it ends. Sampling continues independently. diag-status reports the most
recent transfer. A confirmed slot means House 2 acknowledged a synced write.
The sender retries and resends up to the latest 16 Watch minutes, never
complete logs or device names. Longer gaps remain in the local Watch archive.
The receiver uses the existing paired TLS path, verifies the source and key,
accepts only validated House 1 metric rows, and stores house1.log/house1.prev
in /data/g5tc-diag on House 2 (6 MiB each). Read the most recent records with
tail -n 5 /data/g5tc-diag/house1.log on House 2. Clock skew may reject rows.
Watch timestamps use router time. A hard crash can lose the last unsent sample.

To disable transfers, run g5tc-home-manager diag-disable on House 1. Allow up
to 30 seconds for an in-flight call and worker to stop. If you also want to
stop the local Watch, touch /data/g5tc-diag/watch.stop. V3 is independent.

## 0.7.0 · Updates und Automatisierungen ab Master 0.8.0

Beide gekoppelten Router einmal per SSH mit upgrade.sh auf 0.7.0 bringen.
Das Skript installiert einen Wiederherstellungsaufruf in der bestehenden
procd-Startdatei. Vorherigen Stand und Geräteverzeichnis sichern. Der laufende
Home Manager wird neu gestartet. Modem, OpenWrt, APK, AdGuard und Tailscale
werden durch das OTA-Verfahren nicht aktualisiert.

Unter Start → Updates und Automatisierungen → Auf Updates prüfen den
Kanal wählen. Jeder Router braucht HTTPS-Zugriff auf GitHub und dessen
Release-CDN, eine korrekte Uhr und vertrauenswürdige System-CA-Zertifikate.
Beta und Entwicklung sind leer, bis dort ein Release veröffentlicht wurde.
Bei „Beide Häuser“ die Seite geöffnet lassen. Haus 2 startet zuerst, die App
wartet auf Dienstbereitschaft und gleiche Geräteprüfsummen. Ein Schließen
unterbricht die weitere Abfolge. Ein bereits gestarteter Router arbeitet
selbständig weiter. Bei unklarer Rückmeldung zuerst Status aktualisieren.

Der admin-authentifizierte POST /v1/admin/ops verwendet dieselben
LAN- und VPN-Beschränkungen wie die DNS-Verwaltung. Der gekoppelte Peer
kann einen Auftrag für das jeweils lokale Haus weiterreichen. Der Router
prüft den RSA-Schlüssel aus ota-key.pem gegen den signierten Katalog,
Version, Kanal, Produkt, Datenformat 2, Länge, SHA-256 und Programmversion.
Nur höhere dreiteilige Versionsnummern sind zugelassen. Mindestens 64 MiB
müssen frei sein. Das neue Programm muss den Start, lokale DNS-Prüfung,
Gerätedaten und die konfigurierten Listener bestätigen. Bei ausbleibender
Bestätigung innerhalb von 90 Sekunden wird der vorherige Dienst wieder
eingesetzt. Die letzte Version und eine Kopie der Registrierung verbleiben
in ota-previous und ota-registry.bak. Neuere Gerätedaten werden bei einer
Rücknahme nicht überschrieben. Bei recovery-required lokal per SSH prüfen,
ob der Dienst startet und ob ota-rescue existiert. Keine Schlüssel löschen.

Regeln sind je Haus separat gespeichert. Die letzten 48 Ereignisse bleiben
lokal. Überwacht werden ausbleibende und wieder bestätigte Abgleiche, CPU,
verfügbarer RAM, DNS und lokale Backup-Protokolle. Der normale beidseitige
Abgleich bleibt immer aktiv. Ein gleichmäßiger Rückgang von mindestens
64 MiB über fünf Minuten löst ebenfalls eine Prozessübersicht aus.
Bei aktivierter DHCP-Meldung bildet der erste Abruf die Ausgangsliste,
danach werden neue MACs bis zum Dienstneustart erfasst. Eine neue MAC
beweist keinen fremden Zugriff. Backup-Prüfung setzt ein vorhandenes
Cron-Protokoll in /tmp/g5tc-backup-auto.log oder /tmp/g5tc-backup.log voraus.
Bei eingeschalteter Wiederholung kann nach einer Wartezeit
das installierte backup-auto.sh erneut laufen (Details unter 0.8.3). AdGuard-Neustart nach drei
DNS-Fehlern frühestens eine Minute nach Dienststart und höchstens alle
30 Minuten. Beide Eingriffe und die DHCP-Meldung sind anfangs ausgeschaltet.
Handy-Meldungen sind optional. Android fragt etwa alle 15 Minuten oder
später über verfügbare gekoppelte Verbindungen das jüngste Ereignis ab.

Release-Verfahren für Maintainer
- Version in main.go, upgrade.sh und release/router.json gemeinsam erhöhen.
  Die Angaben channel, version und notes mit dem getesteten Stand übernehmen.
- Der Push auf main mit geänderter release/router.json startet die geschützte
  Signierung. Die APK bleibt ein Actions-Artefakt. Nur das ARM64-Programm
  und catalog.json werden unter ota-stable, ota-beta oder ota-development
  veröffentlicht. Der manuelle Workflow signiert ohne Veröffentlichung.
- Das signierte Format ist SHA256withRSA über G5TC-HOME-OTA-V1 plus LF
  gefolgt von den exakten Payload-Bytes. Ein Schlüsselwechsel benötigt
  eine vorab mit dem bisherigen Schlüssel signierte Übergangsversion.

### Home Manager 0.7.1 und Master 0.8.1

Das Update über den stabilen Kanal installiert zuerst Haus 2. Die App prüft
Version, Update-Ergebnis, DNS und die gemeinsame Geräteliste vor Haus 1.
Bei einem Abbruch den Status beider Häuser erneut abfragen. Die zusätzlichen
Details werden separat mit der Aktion `inspect` geladen. Ein Gateway auf
0.7.0 unterstützt diese Aktion erst nach seinem eigenen Update.

Die Zeitangabe vergleicht den Router mit der Handyuhr. Abweichungen über
60 Sekunden lösen eine Warnung aus. Die Messung entfällt bei mehr als fünf
Sekunden Laufzeit oder einem erkannten Zeitsprung am Handy. Neue Ereignisse
aus derselben Boot-Sitzung werden über die Routerlaufzeit datiert. Ältere
Zeitangaben sind Schätzungen. Die App merkt sich die erste Zuordnung pro
Handy. Routeruhr, Zeitzone, NITZ und Cron bleiben unverändert. Erst nach
Abschluss einer laufenden Messreihe die Systemzeit korrigieren. Die neue
Diagnoseübertragung ordnet Messwerte innerhalb eines Routerstarts nach
Laufzeit, auch wenn dieselbe Uhrzeit zweimal vorkommt.

Unter **Wartung → Backups** das Haus auswählen. Ein Tagesbackup nutzt
das installierte backup-auto.sh. Ein vorhandenes Tagesarchiv bleibt bestehen.
Die App prüft Protokoll und Archiv, jedoch keine Wiederherstellung.
Eine bestätigte Sicherung markiert offene Backup-Fehler als behoben.
Die zusätzliche Aufbewahrungsregel ist je Haus separat einzuschalten.
Vorgeschlagen werden 7 Tages- und 4 Wochenkopien in Haus 1 sowie 4 und 2
in Haus 2. Ältere Einträge können schon beim nächsten Prüflauf entfallen.
Die bestehende Rotation im Cron-Skript gilt weiterhin. Baseline, Postpair
und Archive anderer Häuser sind von der Zusatzregel ausgenommen.

Nur mit der zweiten Option darf bei Platzmangel bis auf 3 Tages- und
1 Wochenkopie reduziert werden. Das Programm zählt belegte Blöcke erst
beim letzten Hardlink und plant die zusätzliche Kürzung nur, wenn sich
damit die berechnete Startreserve erreichen lässt. Sie beträgt mindestens
768 MiB und berücksichtigt bei größeren Archiven 512 MiB Reserve plus
Archivgröße und 32 MiB Spielraum. Bei weiterem Platzmangel Sicherungen
extern verifizieren und auslagern. Die Reserve ist keine Garantie für
die Größe des nächsten Backups.

### Home Manager 0.8.1 (Beta) und Master 0.9.0

Unter Wartung → Updates kann die UTC-Automatik **je Haus** eingeschaltet
werden. Ohne frühere Aktivierung ist sie aus. Bei OTA bleibt die Einstellung erhalten. Zuerst Haus 2
im Beta-Kanal aktualisieren, anschließend dort aktivieren. Haus 1 bleibt
unverändert, bis er separat aktualisiert und aktiviert wird.

Nach mindestens 90 Sekunden fragt der Dienst pool.ntp.org (UDP/123) und
vier HTTPS-Quellen parallel ab (Google, Cloudflare, Microsoft und GitHub).
Alle HTTPS-Abfragen prüfen TLS-Zertifikate, lehnen Umleitungen und positive
Age-Werte ab und verwenden eine zufällige Anfragekennung. Die Gegenstellen
sehen die öffentliche Internet-IP. Es werden keine lokalen Gerätedaten gesendet.

NTP und zwei HTTPS-Anbieter müssen jeweils paarweise bis auf drei Sekunden
übereinstimmen. GitHub und Microsoft zählen zusammen höchstens einmal.
Ohne passendes Paar bleibt die Uhr unverändert. Die App zeigt das gewählte
Paar und die Abweichungen zu NTP im Status. Nach bestätigter UTC prüft der
Dienst nach 15 Minuten, sonst nach zwei Minuten erneut. Android zeigt den
unabhängigen Vergleich mit der Handyuhr.

Korrekturen von höchstens 30 Sekunden oder der bekannte NITZ-Vorlauf
von einer bzw. zwei Stunden (±15 Sekunden) sind erlaubt. Unter fünf
Sekunden wird nichts gestellt. Es gibt mindestens 30 Minuten Abstand
zwischen Stellversuchen im selben Dienstlauf. Backup-/OTA-Sperren, alte
und neue UTC-/Ortszeit-Wartungsfenster (03–05 Uhr), Datumswechsel und
Schutzpausen blockieren einen Zeitsprung. Auch abgelaufene Schutzpausen,
die durch eine rückwärts gestellte Uhr wieder aktiv würden, werden
berücksichtigt. NITZ-Konfiguration, Firewall, Mobilfunk- und DNS-Dienste
bleiben unverändert. Die Firmware kann die Uhr erneut überschreiben;
die Automatik prüft weiter, ohne einen Zeitkonflikt im Sekundentakt
auszutragen.

Nur die tatsächliche Systemuhr wird gestellt, nicht der herstellereigene
SNTP-Status. Der Schalter und Status gehören zum Home Manager.
Zum sofortigen Ausschalten kann die Option in der Master-App deaktiviert
werden; alternativ entfernt root /data/g5tc-manager/clock.enabled.
Das stellt die Uhr nicht zurück. Der erste Router-Neustart nach
Aktivierung muss ausdrücklich am Gerät geprüft werden. Die Beta ist
kein Ersatz für diese Prüfung.

### Home Manager 0.8.2 (Beta) und Master 0.9.1

Die erste Installation merkt sich die Linux-Boot-ID. Ein neuer Dienstprozess,
ein OTA-Update oder die Erstinstallation löst keinen Routerneustart und keine
Startmeldung aus. Bei geänderter Boot-ID misst der Manager ab Systemstart
über /proc/uptime. Er prüft rund alle zehn Sekunden den lokalen DNS-Probe,
das aktive Tailscale-Interface mit der erwarteten IP, einen bestätigten
Geräteabgleich innerhalb der letzten 30 Sekunden und bei aktivierter
UTC-Automatik deren unabhängiges Ergebnis. Der Verlauf meldet die erste
gemeinsame Bereitschaft oder nach zehn Minuten die offenen Punkte. Wenn der
Dienst erst später startet, gibt es keine rückwirkende Bestätigung.
Eine deaktivierte UTC-Automatik wird als aus ausgewiesen. Für einen Bericht
muss der Manager laufen und auf /data schreiben können. Das Verfahren ist
kein externer Ausfallmelder. Es löst weder Neustarts noch Zeitänderungen aus.

Master 0.9.0 zeigt den Bericht bereits im Verlauf. Master 0.9.1 prüft bei
aktivierten Handy-Meldungen zusätzlich den letzten Startbericht im Verlauf
separat vom neuesten allgemeinen Ereignis. Die Anzeige hängt vom Android-
Abruf und der Erreichbarkeit ab. Es bleiben bis zu 48 Ereignisse gespeichert.

Die Aufbewahrung bleibt ein Opt-in je Haus. Die Zahlen begrenzen zunächst
die regulären Einträge unabhängig vom freien Speicher. Die zweite Option
erlaubt zusätzliche Kürzungen bei Platzmangel. Sie bevorzugt ältere
Tagesarchive ohne geschützte Hardlinks. Alle Namen einer Datei müssen
löschbar sein, damit die Platzregel sie berücksichtigt. Für ein Archiv, das
z. B. auch als geschützte Wochenkopie erhalten bleiben muss, wird kein
Speichergewinn angenommen. Vor dem Löschen wird der Bestand erneut geprüft.
Die Platzregel schützt die jüngsten drei Tagesnamen und den jüngsten
Wochennamen, sofern vorhanden. Diese können dieselben Daten enthalten.
Die reguläre Rotation und das vorhandene Cron-Skript bleiben eigenständig.
Bei 7 Tages- und 4 Wochenkopien wird im Rahmen der bisherigen Obergrenzen
möglichst lange aufbewahrt. Gelöschte Kopien lassen sich nicht zurückholen.

### Home Manager 0.8.3 (Beta) und Master 0.9.2

In Wartung → Regeln je Haus „Unvollständiges Backup melden“ und die
Wiederholung aktivieren. Vorhandene Schalter bleiben erhalten. Die bisherige
Regel erlaubt jetzt bis zu drei zusätzliche Skriptstarts pro UTC-Tag bei
Änderungen an Quelldateien vor oder während der Archivierung. Die Wartezeit
ab dem letzten Fehler beträgt mindestens 5, dann 15, dann 30 Minuten.
Bei anderen Fehlern bleibt es bei höchstens einem zusätzlichen Start.
Ein bereits genutzter Versuch aus 0.8.2 zählt mit. Manuelle Starts und
interne Versuche des installierten Skripts sind davon unabhängig.
Keine automatischen Wiederholungen für Fehler von gestern oder wenn ein
heutiges Tagesarchiv vorliegt. Beim Wechsel des UTC-Tages gilt wieder
der reguläre Zeitplan. Sperren, Speichergrenzen und die Pause 04:25 bis
04:40 Uhr Routerzeit gelten weiterhin. Die Minute der nächsten Prüfung
und laufende Wartung können den Start verschieben.

Wartung → Backups → Backup-Protokoll anzeigen zeigt die letzten 16 erfassten
Ergebnisse. Die App rechnet die vom Router gemeldeten Zeiten in die lokale
Zeitzone um. Der Manager speichert nur klassifizierte Ergebnisse mit
Zeitstempel und den Tageszähler atomar in /data/g5tc-manager/backup-results.log.
Bekannte UCI-Dateinamen werden angezeigt, andere Pfade und freie Fehlermeldungen
bleiben lokal in /tmp. Nach einem Neustart ohne temporäres Protokoll wird ein
gespeicherter Erfolg nur bei passendem Archivdatum und frischem Ergebnis
angezeigt. Unbeobachtete Cron-Läufe lassen sich nicht rekonstruieren.
Die Ansicht prüft keine Entschlüsselung. Der Verlauf meldet Start und Ergebnis
der Wiederholungen. Die bestehende Prüflogik des Archivierungsprogramms,
Cron, die Aufbewahrung und die ZTE-Konfiguration bleiben unverändert.

### Netzwerkzentrale · Home Manager 0.9.0 Beta und Master 1.0.0

Die Netzwerkzentrale befindet sich auf der Startseite von Master. Beim gestaffelten Update zuerst einen direkt gekoppelten Router aktualisieren. Ein alter Zugangsrouter kann neue Netzwerkabfragen an den Partner ablehnen. Die vorhandenen Befehle und die bisherige Geräteverwaltung bleiben verfügbar.

- **Karte.** Die App liest im Vordergrund ungefähr alle 12 Sekunden beide Häuser. DHCP, IPv4-Nachbarn und lokale WLAN-Stationen werden nach MAC-Adresse gruppiert. Leases beweisen keine aktuelle Verbindung. Ein WLAN-Interface belegt keine Zuordnung zu einem externen Mesh-Knoten. Ohne bestätigte Zuordnung bleibt sie offen. Datenraten basieren auf Differenzen von WLAN-Zählern oder aktiven IPv4-Conntrack-Einträgen. Offloading, Verbindungsende und Zählerwechsel können die Schätzung verfälschen. Standardmäßig bleiben die Zählereinstellungen des Kernels unverändert.
- **Funk.** Pro Haus separat einschalten. Einmal pro Minute drei ICMP-Pakete an 1.1.1.1 und eines an den Partner. Routerlast und Antwortzeiten können das Intervall verlängern. Lokale Rohwerte hängen von der Firmware ab. Die letzten 4320 Zehn-Minuten-Stichproben werden im RAM gehalten und etwa stündlich gesichert. Der Vergleich mit dem Median der letzten 24 Stunden ist ein Hinweis. Eine Mastüberlastung lässt sich damit nicht beweisen.
- **Diagnose.** Die vorhandenen Regeln bleiben gültig. Bei länger fehlendem Geräteabgleich, mehrfachen DNS-Fehlern und vor jedem erlaubten AdGuard-Neustart speichert der Manager eine kompakte Diagnose unter /data/g5tc-manager/network-fault. Ein Neustart des Routers wird nie ausgelöst. Die Messung des Partner-Pings ist unabhängig vom bestätigten Geräteabgleich.
- **Schutz.** Optional meldet der Router neue Geräte, Spitzen über 100 Mbit/s im Download oder 25 Mbit/s im Upload sowie mindestens zehn NXDOMAIN- oder Sicherheitsmeldungen unter den letzten 200 AdGuard-Einträgen in 60 Sekunden. Fehlalarme sind möglich. Die zusätzliche Sperre übernimmt bei Aktivierung aktuelle DHCP-Geräte als bekannt. Sie erfasst neu beobachtete, über DHCP und Nachbartabelle bestätigte Geräte nach dem ersten Scan. Eine MAC-Sperre im Forwarding läuft nach 900 Sekunden im Kernel aus. LAN-interne Kommunikation, Routerzugriff und bereits ausgelagerte Datenströme können weiterlaufen. Keine vollständige Isolation.
- **Gaming.** Nur mit freier noqueue-Konfiguration auf Mobilfunk und LAN sowie tc, HTB, fq_codel und CLASSIFY. Die eingegebenen Raten begrenzen das gesamte Haus. Der gewählte IPv4-Client erhält Vorrang bei konkurrierender Last. Der LAN-Shaper kann auch lokale Übertragungen betreffen. Nur in einem geeigneten Zeitfenster testen.
- **IPv4-Ausgang.** Am Zielhaus zunächst die Freigabe auf der Karte aktivieren. Dann im Quellhaus das betreffende Gerät wählen. Beide benötigen aktives Site-to-Site, wg, Kernel-WireGuard, Policy-Routing und UDP 51945 zwischen den Tailscale-Adressen. Auf beiden werden nur für den Versuch Schlüssel erzeugt. Das Zusatznetz 10.249.97.0/30, Tabelle 19445 und Regelpriorität 4945 müssen frei sein. Die Ethernet-Adresse und der Lease werden geprüft. Die Regel betrifft nur den ausgewählten IPv4-Absender. Private Bereiche, lokal aufgelöstes DNS und IPv6 bleiben auf ihrem bisherigen Weg. Bei Rücknahme gilt wieder der normale Anschluss. Kein Schutz vor einem Wechsel der öffentlichen IP. Alte Verbindungen können abbrechen.
- **Sitzungen.** Pro Haus maximal eine Gaming- oder IPv4-Sitzung, maximal 15 Minuten bei laufendem Manager. Manuell über „Sitzung beenden“ abbrechen. Die Sitzung wird bei ungültiger Gerätezuordnung oder verlorenem Tunnel zurückgenommen. Ein Dienstneustart versucht, die im RAM protokollierten Regeln zu entfernen. Bei einem abgestürzten Manager kann die Rücknahme bis zum Dienststart ausbleiben. Bei einer Warnung die Regeln prüfen und keine weiteren Sitzungen starten.
- **Windows.** Siehe [PC-Agent](../windows/README.md). Aufwecken über die bestehende Wake-on-LAN-Seite.
- **Kopien.** Beide Seiten müssen die Replikation ausdrücklich aktivieren. Der Empfänger ruft stündlich das jüngste bestätigte, bereits verschlüsselte Tagesarchiv ab. Der Empfang erfordert Platz für die neue Datei zusätzlich zur bisherigen Kopie, dem lokalen Startbedarf und 8 MiB Reserve. Maximal 384 MiB je Archiv. Die Prüfung umfasst age-Kopf, Länge und SHA-256. Entschlüsselung und Wiederherstellung müssen separat getestet werden. Die einzige Partnerkopie liegt unter /data/g5tc-mirror/houseN-latest.tar.gz.age, N steht für das Quellhaus. Ausschalten beendet zukünftige Abrufe. Es löscht keine vorhandene Kopie.

### Netzwerkzentrale · Home Manager 0.9.1 Beta und Master 1.1.0

- **Laptop einrichten.** Unter PCs das Routerprofil aus Master übernehmen, auf dem Windows-Laptop speichern und den angezeigten Code mit Master scannen. [Anleitung für den Windows-Agenten](../windows/README.md). Je Haus wird ein anderer Schlüssel geprüft. Unterwegs ist nur die beim Koppeln angegebene Tailscale-Quelladresse mit passendem Schlüssel für den Statusabruf des jeweiligen PCs freigegeben. Die bestehende Freigabeliste für die Verwaltung bleibt separat. Ein Wechsel der Quelle verwirft ausstehende Aktionen bei der nächsten Meldung. Windows fragt alle acht Sekunden ab. Nach 25 Sekunden ohne Meldung gilt der Agent als offline. Die App ordnet die jüngste Meldung der gemeinsamen Laptop-ID zu.
- **Gerätekarte.** Gruppen lassen sich auf- und zuklappen. Direkt verbundene WLAN-Geräte werden aus iw, iwinfo und hostapd abgefragt. Für jedes Gerät verwenden wir die aktuelle Empfangsstärke oder das Stationsmittel. Ungültige Werte wie 0 dBm bleiben ausgeblendet. Wenn ein externer Mesh-Knoten keine Stationsdaten an den Router liefert, kann die App die letzte Funkstrecke nicht messen.
- **Datenraten.** Bei ausgeschalteten IPv4-Zählern kann die App eine 15-minütige Messung anbieten. Dabei wird nur bei Bestätigung nf_conntrack_acct zur Laufzeit aktiviert. Die Messung betrifft den ganzen Router und benötigt zusätzlichen RAM. Eine neue Verbindung am Zielgerät starten und zwei Aktualisierungen abwarten. Bereits aktive Systemzähler bleiben unangetastet. Ein Journal in /tmp dient bei einem Dienstabbruch zur Rücknahme beim nächsten Start. Paketbeschleunigung und kurzlebige Verbindungen können die Schätzung verfälschen.
- **Partner darf über dieses Haus surfen.** Für einen Laptop in Haus 2 mit Ausgang in Haus 1 auf der Karte von Haus 1 die Freigabe einschalten. In Haus 2 den Laptop antippen und Internet über Haus 1 bestätigen. Die Freigabe bleibt bis zum Widerruf bestehen. Die einzelne Sitzung endet nach 15 Minuten oder über Sitzung beenden. Werden keine weiteren Sitzungen gewünscht, zusätzlich die Freigabe in Haus 1 ausschalten.

### Gaming · Home Manager 0.9.2 Beta und Master 1.2.0

Unter Netzwerkzentrale → Karte das Haus wählen und Gaming-Modus öffnen. Alternativ ein einzelnes Gerät antippen. Der Router speichert ein Profil je Haus mit MAC-Adresse, Obergrenzen, Laufzeit, dynamischer Anpassung und Autostart. Die beiden Schalter sind anfangs aus. Die IPv4-Ausleitung zum Partner bleibt auf 15 Minuten begrenzt und ist während einer Gaming-Sitzung nicht verfügbar.

1. **Messen.** Der optionale Kurztest sendet per HTTPS zwei Downloads zu je 8 MiB und zwei Uploads zu je 2 MiB an speed.cloudflare.com. Die Uploads enthalten nur Nullbytes. Das verbraucht rund 20 MiB plus Protokolldaten und kann den Anschluss kurz auslasten. Pro Richtung ergeben 85 % der niedrigeren gemessenen Rate den gerundeten Vorschlag. Kleine Transfers, TLS, konkurrierende Daten und Routerleistung können das Ergebnis drücken. Nach 15 Minuten verfällt der Vorschlag. Manuelle Eingaben sind immer möglich.
2. **Konfigurieren.** Ein Zielgerät auswählen, Vorschlag überprüfen oder individuelle Limits eingeben. 15 Minuten, 1 Stunde, 3 Stunden oder bis zum Stoppen wählen. Speichern übernimmt das Profil ohne unmittelbare Aktivierung. Starten speichert und priorisiert das Gerät. Das Limit umfasst das ganze Haus und kann auch lokale Übertragungen auf der LAN-Brücke beeinflussen. Bei Verbindungsverlust, Wechsel der Zuordnung, WAN-Wechsel oder Fehlern kann eine Sitzung vorzeitig enden.
3. **Latenz beobachten.** Der Router prüft während einer Sitzung per Ping 1.1.1.1. Für einen Ruhewert braucht er zwei verwertbare Stichproben unter 10 % beider Limits. Ab 50 % Auslastung einer Richtung vergleicht er deren Lastphase mit der niedrigsten der letzten zwölf Ruheproben. Die Differenz ist ein Hinweis auf Warteschlangen, auch Mobilfunkschwankungen können sie verursachen. Die Messung bezieht sich auf den Anschluss, der tatsächliche Spielserver kann andere Laufzeiten haben.
4. **Dynamisch anpassen.** Zwei belastete Messungen mit jeweils mindestens 30 ms zusätzlicher Latenz senken die betroffene Richtung um rund 10 %. Drei belastete Messungen mit höchstens 10 ms Aufschlag erlauben eine Erhöhung um rund 5 % des ursprünglichen Limits. Die Grenzen bleiben bei 50–100 % des Profils und mindestens 2 Mbit/s. Fehlende Messwerte und Paketverluste unterbrechen die Serie. Die Änderungen bleiben auf die Sitzung beschränkt.
5. **Autostart.** Nur für bekannte Geräte aktivierbar. Der Router prüft DHCP, MAC-Adresse und Erreichbarkeit. Die Erkennung folgt der Netzwerkkarte, ein Wechsel von WLAN auf Ethernet kann eine andere MAC ergeben. Vier aufeinanderfolgende Abwesenheitsprüfungen und zwei Anwesenheitsprüfungen lösen nach dem Speichern einen neuen Start aus. Nach einem Dienststart kann ein bereits erreichbares Gerät ebenfalls erkannt werden. Bei manueller Beendigung bleibt die Automatik für die nächste Verbindung aktiv. Über Autostart ausschalten lässt sie sich separat deaktivieren.
6. **Gerätewerte.** Unter Messwerte prüfen zeigt die Karte, welche Zähler die Firmware liefert. Download und Upload werden einzeln aus den WLAN-Zählern oder aus IPv4-Verbindungen mit unveränderter Gerätezuordnung geschätzt. Unter 1 kbit/s schließt Leerlauf ein. Fehlt eine Quelle oder eine vorherige Messung, bleibt die Richtung unbekannt.
