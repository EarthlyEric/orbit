# ADR 0018: Android applicationId

- Status: Accepted
- Date: 2026-11-24

## Context

The Android application ID was initially a development placeholder. The user
explicitly selected `dev.destinysoul.orbit`; Google Maps Android API-key
restrictions and Play installation identity must use this value.

## Decision

- Set the Android Gradle `applicationId` to `dev.destinysoul.orbit`.
- Keep Kotlin/Android resource `namespace` at `dev.orbit.selfhosted` to avoid an
  unnecessary source-package migration; Android permits the install application
  ID to differ from the source namespace.
- Use `dev.destinysoul.orbit` when restricting Google Maps API keys by Android
  package name. A key must also be restricted by signing-certificate SHA-1 and
  Maps SDK for Android API.
- The debug keystore is local development signing only. Release signing and
  Google Play publication identity remain undecided; do not claim the debug
  fingerprint is a release credential.

## Consequences

- Changing the install application ID creates a distinct Android package; local
  installs under the former placeholder do not upgrade it.
- CI and local builds may inject `MAPS_API_KEY`, but no key is committed.
- Go module path and Orbit product branding are unchanged.
