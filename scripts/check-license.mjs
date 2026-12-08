import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import fs from "node:fs";
import YAML from "yaml";

// GNU's https://www.gnu.org/licenses/gpl-3.0.txt, LF normalized.
// No network access is required to verify the checked-in license.
const text = fs.readFileSync("LICENSE", "utf8").replaceAll("\r\n", "\n");
assert.equal(createHash("sha256").update(text).digest("hex"),
  "3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986",
  "LICENSE must retain the official GPL v3 text");
const readJSON = (file) => JSON.parse(fs.readFileSync(file, "utf8"));
for (const file of ["package.json", "console/package.json"]) {
  assert.equal(readJSON(file).license, "GPL-3.0-only", file);
}
const lock = readJSON("package-lock.json");
for (const entry of ["", "console"]) assert.equal(lock.packages[entry].license, "GPL-3.0-only");
const spec = YAML.parse(fs.readFileSync("contracts/openapi.yaml", "utf8"));
assert.equal(spec.info.license.identifier, "GPL-3.0-only");
assert(fs.readFileSync("README.md", "utf8").includes("GPL-3.0-only"));
console.log("PASS: official GPL v3 text, SPDX metadata, workspace lockfile, OpenAPI and README");
