# ADR 0002 — API 36 build and emulator baseline

Status: accepted; build and device verification pending.

- User requires the 2026 Google Play API 36 target baseline. Raise compileSdk
  and targetSdk from 35 to 36; minSdk stays 26. M0 remains a development skeleton,
  not a claim of Google Play release readiness.
- Use stable AGP 8.10.1: official compatibility table supports API 36,
  Gradle 8.11.1, JDK 17+, Build Tools 35.0.0. Keep pinned Kotlin 2.1.20
  and existing Gradle wrapper; validate rather than suppress compatibility errors.
  Source: https://developer.android.com/build/releases/past-releases/agp-8-10-0-release-notes
- API 37 preview emulator failed Espresso initialization with
  `NoSuchMethodException: android.hardware.input.InputManager.getInstance []`.
  Prefer stable API 36 emulator; do not introduce alpha test libraries to
  make a preview-only environment pass. Earlier API 35 build evidence is historical.
