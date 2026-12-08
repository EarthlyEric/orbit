# ADR 0017: Android Google Maps SDK and explicit address lookup

- Status: Accepted
- Date: 2026-11-24

## Context

M2 adds an Android map for locations already authorized by Orbit REST. The previous
MapLibre/self-hosted-style UI required every test Instance to publish a map style,
which prevented the requested AVD acceptance path. The user selected Google Maps SDK
for Android and asked that its API key be injected at build/CI time. This is a
third-party map-rendering choice and must be disclosed; it does not change Orbit's
self-hosted API/database or location authorization.

## Decision

1. Pin `com.google.android.gms:play-services-maps:20.1.0`. Use the Maps SDK mobile
   Essentials path without a Google Map ID, cloud styling, Street View, or other
   billable SKU. A Map ID would use Dynamic Maps pricing. Google states mobile Maps
   SDK usage/SKU is unlimited no-cost under its current terms and quotas; a Cloud
   billing project and API key are still required. Recheck current Google pricing
   and terms before release; do not promise that Geocoding is unlimited.
2. Obtain `MAPS_API_KEY` from a local environment variable or Gradle property and
   optionally GitHub Actions secret `GOOGLE_MAPS_ANDROID_API_KEY`. Never commit a
   key. Keys embedded in an APK are recoverable, not application secrets: restrict
   the key to package `dev.destinysoul.orbit`, the relevant signing-certificate
   SHA-1, and Maps SDK for Android only; configure quotas and billing alerts.
   CI without a key must still build and show the no-map state.
3. Do not pass Orbit Bearer/refresh tokens, account identifiers, or API responses
   to Google Maps. Google Maps SDK map and camera requests are a third-party data
   flow; the app passes the already-authorized marker coordinates to the SDK for
   rendering. Explain this before map use and in privacy documentation. No Google
   map traffic is used for location upload, storage, authorization, or realtime.
4. M2 has no coordinate-to-address feature and must not reverse-geocode friends.
   `current_place` stays null. If a later explicit user action needs an address,
   use Android's system `android.location.Geocoder`, not the billable Google
   Geocoding API; check `Geocoder.isPresent()`, use its asynchronous API where
   available, tolerate no result, and disclose that system implementations may
   use network services. Never persist or infer a Place automatically from this.
5. Continue to render only current, authorized REST locations; marker color/state
   comes from Orbit semantic tokens and status text remains accessible. Without a
   key, map rendering is disabled while list/status details remain available.

## Consequences

- Android no longer requires a server MapLibre style; the optional
  `server_settings.map_style_url` discovery field may remain for Web clients but
  does not gate or style the Android Google map.
- M2 physical-map acceptance requires a restricted key and supported Android
  devices. A no-key build proves compile/tests only, not tile rendering.
- This changes the old self-hosted-map privacy assumption. Google may receive map
  viewport/rendering requests; users must be informed. Orbit continues to self-host
  account, location, friendship, sharing, and realtime data.
- M2 does not use Geocoder and does not implement M5 Place detection.
