# One-script deployment roadmap (fresh rooted G5TC)

This is not yet a complete fresh-router installer. `sh deploy/preflight.sh 1` is read-only and checks physical House 1 (192.168.8.1/24). House 2 is 192.168.254.1/24 and the legacy S2S site ID is reversed. Never copy a live House 2 backup, UCI configs, tokens, certificates, Tailscale state, registry or ACME credentials onto House 1.

## Required ordered stages

1. Verify model, firmware B22, ARM64, root access, persistent /data, local SSH and unchanged mesh. Confirm the local gateway and reserve a free portal VIP outside leases/static devices.
2. Install pinned ARM64 Tailscale; enroll a **new** router identity and obtain its actual tailnet IP. Do not copy state.
3. Install AdGuard Home and the exact existing opt-in Adblock v0.2 implementation with site 1. Preserve vendor DNS/DHCP and mesh; test registered/unregistered clients over IPv4 and IPv6.
4. Install the existing S2S implementation with the correct reversed ID, leaving it paused. Validate early hooks. No automatic route approvals or WAN forwarding.
5. Run router/install.sh with the checksum-verified Home Manager binary. Generate independent native TLS and admin token; run local AdGuard credential setup. Pair both routers using existing authenticated peer bootstrap and verified fingerprints. House 2 remains authoritative. Remote administration is opt-in with exact client allowlist.
6. Configure Home Protect Web at the shared hostname, separate key and certificate. DNS-01 issuance requires local operator authorization, valid time and coordination with the other house. Verify a free VIP and local DNS before applying exact LAN-only HTTPS rules. Enable ACME only after staging succeeds. Never expose admin ports to WAN.
7. Generate site-specific boot recovery, verify listeners and existing mesh cron jobs, install the encrypted backup bundle using the existing **public** recipient only, verify the baseline on Windows, then enable schedule and reboot test.

Missing source prerequisites: exact deployed Tailscale/AdGuard/Adblock/S2S/web-firewall installers and house-independent boot recovery are not in the repository. Obtain and review those scripts (no private config/state), add safe installers with per-house tests, then assemble a single entry point. WOL, HAOS backup export, guest WLAN and live restore are not implemented by this change. Router clock offset remains unresolved. Never advertise this as an all-in-one installer until fresh-hardware testing passes.
