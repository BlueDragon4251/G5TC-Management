# G5TC Management

Two independent Android apps and a native ARM64 OpenWrt router service.

**Priority: Home Protect.** Devices opt in to DNS filtering, can opt out permanently and can pause their own IPv4/IPv6 filtering for 1, 5, 15 or 30 minutes. No root credentials in the app, no per-device admin approval. Router certificate is pinned once per house using its verified SHA-256 fingerprint. A Quick Settings tile pauses/resumes for one minute. Timers run on the router.

G5TC Master is a separate local administrator MVP for viewing and removing/pausing/resuming Companion registrations. Both site profiles can be stored, but only the currently connected Wi-Fi router is managed in this version. Simultaneous/remote management, WOL, guest network and Site-to-Site controls are NOT implemented yet.

## Build
- Router: cd router; go test ./...; CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o g5tc-home-manager .
- Android: JDK 17, Android SDK 35, Gradle 8.9; cd android; gradle :companion:assembleDebug :master:assembleDebug.
- The two APKs have distinct application IDs and separate Android Keystore storage.

See [router deployment and security limitations](router/README.md). Router service requires the already deployed and tested G5TC Adblock v0.2 and does not replace it. Existing manually configured devices are intentionally not migrated. Companion filtering is a separate MAC-based opt-in path and uses the same AdGuard instance. Unregistered clients retain original DNS.

Both apps use native Kotlin Android views, initially German-language UI. No external service, cloud, public port forwarding or embedded secrets. This first implementation requires on-router and real Android-device testing before production use.
