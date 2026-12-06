# G5TC Management

Two independent Android apps and a native ARM64 OpenWrt router service.

**Priority: Home Protect.** Devices opt in to DNS filtering, can opt out permanently and can pause their own IPv4/IPv6 filtering for 1, 5, 15 or 30 minutes. No root credentials in the app, no per-device admin approval. Router certificate is pinned once per house using its verified SHA-256 fingerprint. A Quick Settings tile pauses/resumes for one minute. Timers run on the router.

G5TC Master is a separate local administrator MVP for viewing and removing/pausing/resuming Companion registrations. Both site profiles can be stored, but only the currently connected Wi-Fi router is managed in this version. Simultaneous/remote management, WOL, guest network and Site-to-Site controls are NOT implemented yet.

## Build
- Router: cd router; go test ./...; CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o g5tc-home-manager .
- Android: JDK 17, Android SDK 35, Gradle 8.9; cd android; gradle :companion:testReleaseUnitTest :master:testReleaseUnitTest :companion:assembleRelease :master:assembleRelease. See [signed releases](docs/ANDROID_RELEASE.md) for installable APKs.
- The two APKs have distinct application IDs and separate Android Keystore storage.

See [router deployment and security limitations](router/README.md). Router service requires the already deployed and tested G5TC Adblock v0.2 and does not replace it. Existing manually configured devices are intentionally not migrated. Companion filtering is a separate MAC-based opt-in path and uses the same AdGuard instance. Unregistered clients retain original DNS.

Both apps use native Kotlin Android views, initially German-language UI. No external service, cloud, public port forwarding or embedded secrets. This first implementation requires on-router and real Android-device testing before production use.

## Home Protect 0.2.0

The Companion has a refreshed native UI, system/light/dark appearance selection and state-specific controls. The selected appearance is persisted locally and does not change DNS configuration, enrollment or TLS pinning. Router API and G5TC Master are unchanged. GitHub CI APKs are debug builds; signing keys may vary across runners. If Android refuses an update because of a different signing certificate, do NOT uninstall a registered app without first opting out on the old app (or arranging administrator removal); uninstalling destroys its Keystore token. For reliable future in-place upgrades use a stable, privately held signing key; never publish one in this repository.

## Current Android releases

Home Protect 0.3.0 and Master 0.2.0 support offline QR pairing. Normal CI no longer publishes debug APKs. A manually triggered signed-release workflow produces installable releases after the owner configures the private signing environment. See [setup and migration instructions](docs/ANDROID_RELEASE.md). The router protocol remains compatible with Home Manager 0.1.1.

## BlueIT Android refresh

Home Protect 0.4.0 and Master 0.3.0 use the BlueIT ink/panel/cyan palette and shared native styling, with dark/light/system selection. Master has separate Overview, Devices and Router tabs; only verified local sessions are reported online. Both apps use a dedicated offline CameraX QR scanner, explicit runtime CAMERA permission, and QR import from an image through Android's document picker. The legacy IntentIntegrator/CaptureActivity flow is removed. QR trust, TLS pins, app IDs, token storage, release key and router API are unchanged. Physical camera and permission handling must still be tested on-device; unit tests exercise the decoder, padded Y-plane data and existing strict QR payload parsing.

## Shared household management

Home Protect 0.5.0 preserves the old local registration token as one shared device identity, learns the partner TLS pin from an already trusted router, and performs authenticated roaming visits on foreground refresh and best-effort Android background jobs. WorkManager cannot guarantee immediate execution when the app is killed or battery-restricted. Different per-Wi-Fi MAC addresses need a first authenticated visit; known MACs work without an open app. Master 0.4.0 has a two-router fleet overview, deduplicated Companion device list with last-observed location, manual Adblock controls, S2S pause/enable and exclusion lists, and basic router/Tailscale status. The new apps require Home Manager 0.2.0 for these functions. Partner trust must be bootstrapped separately via SSH on both routers; no S2S activation is automatic. Direct remote Master access from outside both LANs and other advanced router writes are not yet implemented. See [router deployment](router/README.md).

## Private remote administration

Home Manager 0.2.1 adds an opt-in, allowlisted, Master-only Tailscale HTTPS listener on TCP 9445. G5TC Master 0.5.0 prefers local access, supports the private VPN route, and keeps existing pinned certificate and admin credentials. No automatic mutation retry over another route. Home Protect 0.5.1 stays LAN-only. Both apps keep scrollable content above system navigation bars. See router/README.md for deployment and verification. Real-device VPN and firewall restart validation remain required.

## Responsive refresh and remote reliability

Home Manager 0.2.2 restores the exact remote-admin firewall hook immediately after a legacy S2S script operation. Master 0.5.1 separates background reads and mutations, keeps the last authenticated snapshot visibly stale on failures, updates volatile labels in place, and rebuilds tab controls only when their visible structure changes. Remote connect timeout is 15s; read-only fleet requests may retry once on transient network failures, never TLS/auth errors. Writes are never automatically repeated; after an ambiguous blacklist response the app reads the actual target state. Home Protect 0.5.2 no longer disables its controls during periodic reads. Existing credentials, signing and security rules are unchanged. Test actual mobile network behavior and GUI responsiveness on hardware.

## AdGuard management

Home Manager 0.3.0 and Master 0.6.0 add a dedicated per-house DNS tab using the existing authenticated HTTPS and private peer routes. Live statistics, bounded query-log search/pages, existing allow/block lists, curated catalog, rule editing with revision check and quick domain rules are supported. The original loopback AdGuard UI is not exposed or restarted. One-time root-only local credential setup is required using the packaged adguard-setup.sh. DNS settings are read-only for now; no unrestricted upstream or DHCP modifications. Home Protect remains 0.5.2. See router/README.md for installation and limitations.

## Browser companion and custom filter URLs

Home Manager 0.4.0 adds an optional LAN-only Home Protect Web companion for iOS, iPadOS and desktop browsers, sharing the existing device registry and pause logic. Provision trusted HTTPS and a single locally resolved hostname before enabling it (see router/README.md). Master 0.6.1 adds named public Git-hosted custom block/allow lists. No native APK signing or existing native credentials change. Home Protect Android remains 0.5.2.
