# ADR 0003 — API 37 instrumentation compatibility

Status: accepted for testing; device result pending.

- User explicitly selects the installed API 37.0 image. New AVD
  `Orbit_API37_0` uses Google Play x86_64 / 16 KB, Pixel 7.
  The old `Orbit_M0_API37` was already absent before replacement creation.
- Do not download SDKs or system images. Keep compileSdk/targetSdk 36;
  running on API 37 does not require a target change.
- Earlier Espresso initialization failed on removed
  `android.hardware.input.InputManager.getInstance []`.
  Test the stable AndroidX stack: Espresso 3.7.0, runner 1.7.0,
  ext-junit 1.3.0, rather than introducing alpha dependencies or skipping
  assertions. Explicit espresso-core prevents the old Compose BOM from
  retaining an outdated transitive test runtime.
- This supersedes ADR 0002's preference for an API 36 emulator, not its build
  baseline. Re-run actual navigation assertions on API 37. If it still fails,
  retain FAIL/BLOCKED and the exact error; installation alone is not acceptance.
