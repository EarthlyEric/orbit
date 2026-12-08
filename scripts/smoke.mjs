import assert from "node:assert/strict";
import fs from "node:fs";

const base = new URL(process.argv[2] ?? "http://localhost/");
assert(base.pathname.endsWith("/"), "base URL must end with /");
async function request(path) {
  return fetch(new URL(path, base), { redirect: "error", signal: AbortSignal.timeout(8000) });
}
const live = await request("health/live");
assert.equal(live.status, 200);
assert.deepEqual(await live.json(), { status: "ok" });
assert.equal((await request("health/ready")).status, 404, "readiness must not be public");
const discovery = await request(".well-known/orbit");
assert.equal(discovery.status, 200);
assert.equal(discovery.headers.get("cache-control"), "no-store");
const identity = await discovery.json();
assert.equal(identity.product, "orbit");
assert.equal(identity.api_base_path, "/api/v1");
assert.deepEqual(identity.api_versions, [1]);
assert.deepEqual(identity.auth_modes, ["password"]);
assert.equal(typeof identity.server_version, "string");
assert(identity.server_version.length > 0);
assert(["release", "nightly", "debug"].includes(identity.build_channel));
// Release/nightly servers also advertise build_commit (ADR 0028); local compose builds are debug.
// registration_mode is an optional UI hint (present once server settings are migrated).
const optional = ["build_commit", "registration_mode", "map_style_url"];
assert.deepEqual(
  Object.keys(identity).filter((key) => !optional.includes(key)).sort(),
  ["api_base_path", "api_versions", "auth_modes", "build_channel", "instance_id", "product", "server_version"],
);
if (identity.build_channel !== "debug") assert.equal(typeof identity.build_commit, "string");
assert.match(identity.instance_id, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
// Sensitive endpoints must deny anonymous callers (401 once implemented, 404 while not routed); never 2xx.
for (const path of ["api/v1/admin/overview", "api/v1/locations/friends/latest", "api/v1/places"]) {
  const status = (await request(path)).status;
  assert([401, 403, 404].includes(status), `${path} must deny anonymous access, got ${status}`);
}
const consoleResponse = await request("console/");
assert.equal(consoleResponse.status, 200);
assert((await consoleResponse.text()).includes("Orbit Console"));
if (base.pathname !== "/") {
  const bypass = await fetch(new URL("/.well-known/orbit", base), { redirect: "error", signal: AbortSignal.timeout(8000) });
  assert.equal(bypass.status, 404, "deployment prefix must not be bypassed");
}
const stateFile = process.env.ORBIT_SMOKE_STATE ?? ".orbit-smoke-instance";
if (fs.existsSync(stateFile)) assert.equal(fs.readFileSync(stateFile, "utf8"), identity.instance_id, "restart changed instance identity");
else fs.writeFileSync(stateFile, identity.instance_id);
console.log("PASS: discovery, no-store, prefix, public readiness denial, sensitive endpoints closed, Console, instance comparison");
