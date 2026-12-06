# Permanent Android releases

Two distinct application IDs are preserved. Both apps use a single privately held APK signing key (one PKCS12 file, alias `g5tc-release`); the router TLS certificate and the Master bearer token are unrelated and remain unchanged. The signing key must be backed up securely; do not generate a replacement on future builds. If it is lost, ordinary updates of sideloaded apps signed by it are no longer possible.

## One-time setup (owner only)

1. In GitHub Settings → Environments create `android-release`. Restrict deployment branches to `main` and use deployment protection as appropriate. Never run the signing workflow for unreviewed changes.
2. On your trusted Windows computer with PowerShell 7, JDK and authenticated GitHub CLI, run `scripts/setup-signing.ps1 -Upload`. This creates or reuses the private key in `$HOME\.g5tc-signing\g5tc-release.p12`, requests a password without displaying it, uploads the encrypted GitHub Actions environment secrets and stores the public signer fingerprint as an environment variable. It refuses to overwrite a different pinned signer. Back up the key and password offline. Do not put either in git, chat, logs or artifacts.
3. Actions → Signed Android releases → Run workflow → main. Signed APK artifacts are published only if BOTH signatures verify against the pinned fingerprint and both APKs are non-debuggable.

If using the GitHub UI instead, put the base64-encoded PKCS12 in environment secret `G5TC_SIGNING_KEY_B64`, the password in `G5TC_SIGNING_PASSWORD`, and the public certificate SHA-256 (hex, no prefix) in environment variable `G5TC_SIGNING_CERT_SHA256`. Base64 is not encryption; use GitHub's secret field, not a repository variable for the key. Restrict signing to trusted main. No secrets are passed to Gradle builds; the dedicated signing job uses already built unsigned APKs. Normal CI signs only with a disposable test key for validation and never uploads test APKs.

## First transition from debug

Debug signing certificates differ across CI runners. The first release uses a new signing identity. Android will usually reject installing it over a debug APK. First use the old Home Protect app to opt out or use G5TC Master to remove the old device registration. Then uninstall the debug apps, install both verified release APKs and pair again. Android Keystore secrets from the old installation cannot be recovered by the new app. On future releases preserve the application IDs, signing key and increment versionCode. Do not uninstall for a normal update.

## QR pairing (Home Protect 0.3 / Master 0.2)

The QR code is a public TLS pin plus the physical site number: `g5tc-pair:v1:<house>:<64 lower-case hex>`. It contains no admin token or secret. Both apps scan it offline using their camera. They reject invalid formats or a different site, require explicit trust on first pairing / pin change and still enforce TLS pin and IP SAN checks. No QR links are opened. Only trust QR codes from your own router or an already verified administrator app.

An already connected Master can display the QR code after a successful authenticated status request; this is the easiest way to pair other family devices. For bootstrap on the PC, use the public fingerprint obtained via trusted SSH (`g5tc-home-manager fingerprint`) and run `python -m pip install "qrcode[pil]"` followed by `python scripts/pairing-qr.py 2 FINGERPRINT` to generate a local PNG. Do not submit a fingerprint to a third-party QR generator. Manual input remains available. Master authentication still requires its separately provisioned admin token. No router upgrade is necessary.

A QR is not a recovery credential. A device with an existing registration and a lost app token must still be removed by the administrator before re-enrollment. No automatic ownership takeover is allowed.

## Scanner update (Home Protect 0.4 / Master 0.3)

Install as an in-place signed update; no new router certificate or admin token is required. The QR screen requests camera access explicitly. If denied or the camera is unavailable, use **QR-Code aus Bild auswählen** (Android document picker; no broad storage permission) or the existing manual pairing. The camera processes frames on-device; only the validated pairing payload is returned. The old ZXing embedded CaptureActivity was replaced with CameraX plus ZXing core. If there is a device-specific crash, capture `adb logcat -b crash -d` after reproducing it and redact unrelated private content.
