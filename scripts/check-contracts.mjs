import fs from "node:fs";
import assert from "node:assert/strict";
import YAML from "yaml";
import Ajv2020 from "ajv/dist/2020.js";
import addFormats from "ajv-formats";

const spec = YAML.parse(fs.readFileSync("contracts/openapi.yaml", "utf8"));
const ajv = new Ajv2020({ strict: false, allErrors: true });
addFormats(ajv);
const discovery = ajv.compile(spec.components.schemas.ServerDiscovery);
const fixture = {
  instance_id: "c72afe01-00b0-4000-8000-000000000001",
  product: "orbit", api_versions: [1], api_base_path: "/api/v1",
  server_version: "0.4.0-debug", build_channel: "debug", auth_modes: ["password"],
};
assert(discovery(fixture), JSON.stringify(discovery.errors));
const nightlyCommit = "0123456789abcdef0123456789abcdef01234567";
assert(discovery({ ...fixture, server_version: "0.4.0-nightly-0123456", build_channel: "nightly", build_commit: nightlyCommit }));
assert(!discovery({ ...fixture, build_channel: "beta" }));
assert(!discovery({ ...fixture, build_channel: "nightly", build_commit: "0123456" }));
const { build_channel: _omittedChannel, ...withoutChannel } = fixture;
assert(!discovery(withoutChannel));
assert(discovery({ ...fixture, map_style_url: "https://tiles.example.invalid/orbit/style.json" }));
assert(!discovery({ ...fixture, map_style_url: "http://tiles.example.invalid/style.json" }));
assert(!discovery({ ...fixture, map_style_url: "https://tiles.example.invalid/style.json?token=secret" }));
assert(!discovery({ ...fixture, password: "must-not-leak" }));
assert(!discovery({ ...fixture, instance_id: "invalid" }));
assert.equal(spec.paths["/.well-known/orbit"].get.responses["200"].headers["Cache-Control"].schema.const, "no-store");
const currentUser = spec.paths["/me"].get;
assert.deepEqual(currentUser.security ?? spec.security, [{ bearerAuth: [] }]);
assert.equal(currentUser.responses["200"].content["application/json"].schema.$ref, "#/components/schemas/UserProfile");
assert.equal(currentUser.responses["200"].headers["Cache-Control"].$ref, "#/components/headers/NoStore");
const adminLogin = spec.paths["/admin/auth/login"].post;
const adminMFA = spec.paths["/admin/auth/mfa/verify"].post;
const adminLogout = spec.paths["/admin/auth/logout"].post;
const bootstrapStatus = spec.paths["/admin/bootstrap/status"].get;
const bootstrapChallenge = spec.paths["/admin/bootstrap/challenge"].post;
const bootstrapComplete = spec.paths["/admin/bootstrap/complete"].post;
assert.deepEqual(adminLogin.security, []);
assert.equal(adminLogin.responses["200"].content["application/json"].schema.properties.mfa_required.const, true);
assert.equal(adminLogin.parameters[0].$ref, "#/components/parameters/ConsoleOrigin");
assert.deepEqual(adminMFA.security, [{ adminMfaChallenge: [] }]);
assert.equal(adminMFA.responses["204"].description, "MFA verified and session established");
assert.equal(adminLogout.security[0].adminCookie.length, 0);
assert.ok(adminLogout.parameters.some((parameter) => parameter.$ref === "#/components/parameters/ConsoleCsrfToken"));
assert.equal(spec.components.securitySchemes.adminCookie.name, "__Host-orbit-admin-session");
assert.equal(spec.components.securitySchemes.adminMfaChallenge.name, "__Host-orbit-admin-mfa");
assert.deepEqual(bootstrapStatus.security, []);
assert.equal(bootstrapStatus.parameters, undefined);
assert.equal(
  bootstrapStatus.responses["200"].headers["Cache-Control"].$ref,
  "#/components/headers/NoStore",
);
assert.deepEqual(bootstrapChallenge.security, []);
assert.ok(bootstrapChallenge.parameters.some((parameter) => parameter.$ref === "#/components/parameters/ConsoleOrigin"));
assert.ok(bootstrapChallenge.parameters.some((parameter) => parameter.$ref === "#/components/parameters/BootstrapToken"));
assert.deepEqual(bootstrapComplete.security, []);
assert.ok(bootstrapComplete.parameters.some((parameter) => parameter.$ref === "#/components/parameters/ConsoleOrigin"));
assert.ok(bootstrapComplete.parameters.some((parameter) => parameter.$ref === "#/components/parameters/BootstrapToken"));
assert.equal(bootstrapComplete.responses["204"].description, "Owner initialized; no session is created");
assert.equal(spec.components.schemas.BootstrapChallengeRequest.additionalProperties, false);
assert.equal(spec.components.schemas.BootstrapCompleteRequest.additionalProperties, false);
const historyPreferences = spec.paths["/me/location-history/preferences"];
const ownHistory = spec.paths["/me/location-history"];
const ownHistoryRoute = spec.paths["/me/location-history/{tripID}/route"].get;
const sharedHistory = spec.paths["/users/{ownerID}/location-history"].get;
const sharedHistoryRoute = spec.paths["/users/{ownerID}/location-history/{tripID}/route"].get;
assert.deepEqual(historyPreferences.get.security, [{ bearerAuth: [] }]);
assert.deepEqual(historyPreferences.put.security, [{ bearerAuth: [] }]);
assert.equal(
  historyPreferences.put.requestBody.content["application/json"].schema.$ref,
  "#/components/schemas/HistoryPreferenceUpdate",
);
assert.equal(ownHistory.get.parameters[0].$ref, "#/components/parameters/HistoryFrom");
assert.equal(ownHistory.get.parameters[1].$ref, "#/components/parameters/HistoryTo");
assert.equal(ownHistory.delete.responses["204"].description, "History cleared; opt-in preference is unchanged.");
assert.match(sharedHistory.description, /can_view_latest AND can_view_history/);
assert.match(sharedHistoryRoute.description, /same 404/);
assert.match(ownHistoryRoute.description, /gap_before/);
assert.equal(spec.components.schemas.HistoryPreferences.properties.enabled.type, "boolean");
assert.equal(spec.components.schemas.HistoryPreferences.properties.retention_days.maximum, 90);
assert.equal(spec.components.schemas.HistoryRoutePage.additionalProperties, false);
assert.equal(spec.components.schemas.HistoryRoutePoint.additionalProperties, false);
assert.equal(Object.hasOwn(spec.components.schemas.HistoryRoutePoint.properties, "place"), false);
const ws = JSON.parse(fs.readFileSync("contracts/ws-events.schema.json", "utf8"));
const validateWS = ajv.compile(ws);
assert(!validateWS({ type: "unknown", payload: { lat: 0, lon: 0 } }));
console.log("PASS: discovery, user/admin auth-cookie, history consent/authorization/DTO, /me and WS schema assertions");
