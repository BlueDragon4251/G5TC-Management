# G5TC encrypted configuration backup

Standalone tools. No change to Home Manager, network or boot configuration. The bundled official age v1.4.0 binary uses a hybrid post-quantum recipient by default. Upstream archive SHA256 digests are pinned in CI. The router gets ONLY the public recipient. The private identity must be generated and retained on your own Windows computer in a private location; keep a second offline copy. A lost identity means the archive cannot be decrypted. Do not upload the identity to the router, GitHub or chat. Restrict its Windows ACL and use encrypted storage.

## Scope

A project recovery snapshot, not an entire firmware/flash image. Includes regular files in /etc/config, /etc/dropbear, /etc/rc.local, selected /etc/g5tc scripts and G5TC init scripts, /data/g5tc-manager, /data/g5tc-adblock, /data/g5tc-s2s, /data/tailscale and /data/adguardhome. It can contain Wi-Fi credentials, VPN identity, router host keys, admin tokens, ACME/Dynu credentials and browser device hashes. The archive is encrypted at source before any bytes are written to disk. Never distribute a decrypted archive.

Query logs, session/statistics files, staging certificates, previous upgrade backups, transient locks and logs are omitted. Only regular files are included; symlinks are reported, not followed, and enabled G5TC init services are recorded separately. It does NOT include unrelated dashboard software, full vendor firmware, bootloader, mesh-disk flash/state, Android app vaults, Windows files, or a full system image. Read-only snapshot does not stop live services; detects file changes using inode, size, mode and modification time and aborts on detected changes, but is not a transactional filesystem snapshot. A device can change between checks; repeat after important configuration changes. If an optional directory is missing, verify the expected data exists before relying on recovery.

## Commands

Put g5tc-backup and the matching age executable in the same directory. Generate a hybrid identity on Windows with age-keygen.exe -o IDENTITY.txt and derive its public recipient with age-keygen.exe -y IDENTITY.txt. Only transfer the public recipient line to the router.

On the router, as root: g5tc-backup create PUBLIC_RECIPIENT.txt NEW_ARCHIVE.tar.gz.age

The output path must not already exist. Temporary output is encrypted and committed only after complete archive creation and age success. Store it in a root-only directory outside the captured trees. Export the ciphertext by SSH and verify it locally.

On Windows: g5tc-backup.exe verify IDENTITY.txt ARCHIVE.tar.gz.age

Verification decrypts in memory as a stream, checks gzip, all file SHA256s, path policy, manifest and full age authentication. Nothing is extracted. Keep encrypted backups on a second storage medium. Restore preparation: g5tc-backup.exe stage IDENTITY.txt ARCHIVE.tar.gz.age NEW_PRIVATE_DIRECTORY

Stage writes plaintext including secrets to a new directory, preferably a private ACL-protected BitLocker volume. Never stage directly into a router root or shared directory. Failure removes the newly-created staging directory (ordinary deletion is not secure erase). Verify before staging. Original file modes and enabled services are in G5TC-BACKUP.json. Stage does NOT apply configuration or restart anything; do not blindly copy /etc/config or Tailscale identities to another router. Restore only reviewed components to the same physical house and compatible firmware, with local SSH and a rollback backup. A replacement router with another MAC/interface layout needs individual network/IPv6 adaptation. Never run two routers with the same restored Tailscale identity at once. No automatic live restore in this version.

## Build

See .github/workflows/backup.yml. The test job checks archive roundtrip, unsafe paths, corruption, and an actual age encrypt/decrypt roundtrip using generated test keys. No real router secrets are involved.
