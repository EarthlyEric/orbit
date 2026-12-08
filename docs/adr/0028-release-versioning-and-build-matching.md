# ADR 0028 — Release CI, build versions and same-commit client/server matching

- Status: Accepted
- Date: 2026-12-08

## Context

The product owner asked for:

1. A release pipeline that runs when a GitHub release is published, and shows
   `<version>-release` (e.g. `0.4.0-release`) in the Android app and Orbit Console.
2. Nightly builds labelled `<latest release>-nightly-<short sha>`
   (e.g. `0.4.0-nightly-1a2b3c4`).
3. Local/test builds labelled `<latest release>-debug`.
4. Nightly and release apps/Consoles may only connect when they were built from
   the same commit as the server they talk to.

## Decision

1. **Build identity** has three parts: `channel` (`release` | `nightly` | `debug`),
   `base_version` (`MAJOR.MINOR.PATCH`) and `commit` (full 40-char lowercase SHA,
   required for release/nightly, empty for debug). The display version is
   - release: `<base>-release`
   - nightly: `<base>-nightly-<first 7 of commit>`
   - debug: `<base>-debug`
2. **Where the base version comes from**
   - release: the published tag, which must be `vMAJOR.MINOR.PATCH` (or without `v`);
     otherwise the workflow fails.
   - nightly: the latest published (non-pre-release) GitHub release; the repository
     `VERSION` file when none exists yet.
   - debug: the nearest reachable `v*.*.*` git tag, else `VERSION`.
   `scripts/ci-build-identity.sh` computes it in CI; Gradle (`android/app/build.gradle.kts`),
   Vite (`scripts/build-info.mjs`) and the Go/Console Dockerfiles take
   `ORBIT_BUILD_CHANNEL`, `ORBIT_BASE_VERSION`, `ORBIT_BUILD_COMMIT`. With none set, a
   build is `debug`. A malformed stamp fails the build; the Go server also refuses to
   start with a malformed stamp (`internal/buildinfo`, injected with `-ldflags -X`).
3. **Discovery** (`GET /.well-known/orbit`) gains required `build_channel` and optional
   `build_commit` (release/nightly only); `server_version` becomes the display version.
4. **Matching rule** (Android `isBuildCompatible`, Console `isBuildCompatible`):
   - a `debug` client skips the check (local development against any server);
   - a `release` or `nightly` client is compatible only when the server's
     `build_channel` and `build_commit` both equal its own. A missing field (legacy
     server), a `debug` server, or another channel is a mismatch.
   Android reports `DiscoveryIncompatibility.BUILD_MISMATCH` and does not save or use the
   profile; the Console shows a blocking "版本不一致" screen with both versions. Because
   the app and the Console both must equal the server, a nightly app and a nightly Console
   that can both connect are, transitively, the same commit.
5. **`.github/workflows/release.yaml`** runs on `release: published` (skipping the rolling
   `nightly` tag), builds from the tagged commit, refuses to run without signing secrets
   and the Maps key, pushes `orbit-api`, `orbit-console`, `orbit-backup-job` images tagged
   `<base>`, `latest`, `sha-<short>`, and attaches `orbit-<base>-release.apk` plus
   `SHA256SUMS` to the release. `nightly.yaml` now stamps the same identity
   (`ORBIT_VERSION_NAME` is replaced by `ORBIT_BUILD_*`).

## Consequences

- This is a **compatibility gate, not an authorization control**: discovery is public and
  the comparison happens on the client. All authorization stays in the Go service.
- Release/nightly apps must be upgraded together with the server; after a server upgrade
  older apps show the mismatch message until updated. Self-built servers (`debug`) can only
  be used by debug apps/Consoles.
- Pre-ADR-0028 apps reject discovery responses with unknown fields, so they also stop
  connecting to new servers — consistent with the same-commit rule.
- The release versionCode uses the nightly minutes-since-epoch scheme so installs keep
  upgrading in place across channels (ADR 0027).
