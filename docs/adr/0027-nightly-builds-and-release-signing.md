# ADR 0027 — Nightly builds, release signing and GitHub Packages images

- Status: Accepted
- Date: 2026-12-08

## Context

The product owner asked for a nightly CI build that produces a release-signed
Android APK (with the Google Maps key injected) and publishes the server
container images to GitHub Packages. No signing material or API key may be
committed (AGENTS.md §4).

## Decision

1. `.github/workflows/nightly.yaml` runs daily at 18:17 UTC (and on manual
   dispatch). It is skipped when `main` has not moved since the `nightly` tag,
   unless `force` is set.
2. **Signing is environment-only.** `android/app/build.gradle.kts` reads
   `ORBIT_ANDROID_KEYSTORE_FILE`, `ORBIT_ANDROID_KEYSTORE_PASSWORD`,
   `ORBIT_ANDROID_KEY_ALIAS`, `ORBIT_ANDROID_KEY_PASSWORD` from environment
   variables or a local, uncommitted Gradle property. All four or none: a
   partial set fails the build. With none, `assembleRelease` yields an unsigned
   APK. In CI the keystore comes from the base64 secret
   `ORBIT_ANDROID_KEYSTORE_BASE64`, is written to `$RUNNER_TEMP`, and deleted
   after the build.
3. The nightly job **refuses to run** without all signing secrets and
   `GOOGLE_MAPS_ANDROID_API_KEY`; it never publishes an unsigned or map-less
   APK. `apksigner verify` gates the upload.
4. `versionCode` = minutes since the Unix epoch (monotonic, below Android's
   2,100,000,000 limit) via `ORBIT_VERSION_CODE`. Local builds keep `1`.
   `versionName` is superseded by ADR 0028: `<latest release>-nightly-<short sha>`
   stamped through `ORBIT_BUILD_CHANNEL` / `ORBIT_BASE_VERSION` / `ORBIT_BUILD_COMMIT`.
5. Images `orbit-api`, `orbit-console`, `orbit-backup-job` are pushed to
   `ghcr.io/<owner>/` for `linux/amd64` and `linux/arm64`, tagged `nightly`,
   `nightly-<date>` and `sha-<short>`, using only the workflow `GITHUB_TOKEN`
   (`packages: write`, scoped to that job).
6. A rolling `nightly` GitHub pre-release carries the APK and `SHA256SUMS`.

## Consequences

- The Maps key ships inside the APK, as for any Android Maps app; it must be
  restricted in Google Cloud to package `dev.destinysoul.orbit` plus the
  release certificate SHA-1, and to the Maps SDK for Android.
- Losing the keystore means users cannot upgrade in place; the owner keeps an
  offline backup outside GitHub.
- Nightly images are not stable releases; `infrastructure/compose.yaml` keeps
  local builds as the default and can opt in via `ORBIT_API_IMAGE`.
