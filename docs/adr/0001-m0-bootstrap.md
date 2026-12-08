# ADR 0001 — M0 Bootstrap boundaries and instance persistence

Status: accepted for M0 implementation; deployment verification pending.

- Preserve the spec pack and implement BOOT-01..09 only. All authentication,
  roles, location, WebSocket and Place endpoints remain unimplemented (404),
  rather than pretending a UI permission check is authorization.
- Use PostgreSQL `server_instance` with a singleton primary key and UUID created
  once by a transactional migration. Never derive identity from hostname,
  credentials or container ID. Discovery reads this row; a missing row fails startup.
  Backups retain identity. Independent clones must explicitly rotate UUID offline
  before exposing discovery; never rotate an active production instance silently.
- Migrations are embedded, transactionally applied under a PostgreSQL advisory
  lock. Down migration is explicit and destructive only to the M0 identity table;
  repeating up never changes identity. This is not a backup/restore implementation.
- Go module `example.com/orbit/backend` and Android ID `dev.orbit.selfhosted`
  are development placeholders, not claimed domains or release identifiers.
  Android ID was later superseded by the user-selected `dev.destinysoul.orbit`;
  the Go module remains a placeholder.
- Historical M0 license decision was deferred. **Superseded by ADR 0005**:
  the user selected GPL v3, recorded as GPL-3.0-only on 2026-11-22.
  Third-party licenses remain unchanged; release compliance is still required.
- Go 1.27.4 is the stable version reported by go.dev at bootstrap; exact dependency
  versions and checksums are locked by go.mod/go.sum. Node 22 LTS is the baseline.
  Android and web dependency choices will be recorded as they are validated.
- Initial web resolution failed: plugin-react 5.1.2 supports Vite only through
  v7, while selected Vite is 8.3.8. Select plugin-react 6.3.0 (peer Vite ^8)
  rather than bypassing peer checks with --force/--legacy-peer-deps.
- Only the reverse proxy is public. Readiness is internal; liveness and discovery
   expose no infrastructure details. Access logging must not record paths, query,
   bodies, credentials, coordinates or IP addresses.
- Validated Android baseline: Gradle 8.11.1 (official SHA256 pinned), AGP 8.9.2,
  Kotlin/Compose plugin 2.1.20, Compose BOM 2025.04.01, SDK 35 / min 26, Java 21
  running Gradle and JVM 17 bytecode. These compatible pinned versions compiled
  and passed lint/unit tests; newer dependency warnings are retained, not hidden.
- Console uses HashRouter inside `{base}/console/`, with relative asset URLs.
  This avoids baking a self-hosted deployment prefix into the bundle. Health
  resolves relative to the actual document directory, not Vite's dev BASE_URL.
  Route fragments contain no secrets; M0 login collects no credentials.
