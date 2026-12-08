import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";

// Exercise the generator in an isolated scratch tree; never mutate user files.
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "orbit-token-test-"));
try {
  fs.mkdirSync(path.join(scratch, "design"));
  const sourceTokenText = fs.readFileSync("design/mocha.tokens.json", "utf8");
  fs.writeFileSync(path.join(scratch, "design/mocha.tokens.json"), sourceTokenText);
  fs.copyFileSync("design/mocha.tokens.schema.json", path.join(scratch, "design/mocha.tokens.schema.json"));
  const script = path.resolve("scripts/generate-tokens.mjs");
  const run = (...args) => spawnSync(process.execPath, [script, ...args], { cwd: scratch, encoding: "utf8" });
  assert.equal(run().status, 0);
  assert.equal(run("--check").status, 0);
  fs.appendFileSync(path.join(scratch, "console/src/design-system/tokens.css"), "\n/* drift */");
  const drift = run("--check");
  assert.equal(drift.status, 1);
  assert(drift.stderr.includes("Token drift: console/src/design-system/tokens.css"));
  assert.equal(run().status, 0);
  assert.equal(run("--check").status, 0);
  fs.unlinkSync(path.join(scratch, "android/app/src/main/java/dev/orbit/selfhosted/core/design/Color.kt"));
  assert.equal(run("--check").status, 1);
  const invalid = JSON.parse(fs.readFileSync(path.join(scratch, "design/mocha.tokens.json"), "utf8"));
  invalid.interaction.sosHoldDuration.value = 999;
  fs.writeFileSync(path.join(scratch, "design/mocha.tokens.json"), JSON.stringify(invalid));
  const schemaFailure = run();
  assert.equal(schemaFailure.status, 1);
  assert(schemaFailure.stderr.includes("Token schema:"));
  const lowContrast = JSON.parse(sourceTokenText);
  lowContrast.semantic.primaryFixedDim = "{palette.surface1}";
  fs.writeFileSync(path.join(scratch, "design/mocha.tokens.json"), JSON.stringify(lowContrast));
  const contrastFailure = run();
  assert.equal(contrastFailure.status, 1);
  assert(contrastFailure.stderr.includes("WCAG AA contrast failure: semantic.onPrimaryFixedVariant / semantic.primaryFixedDim"));
  console.log("PASS: schema, token generation, contrast guard, clean check, CSS drift rejection, regeneration, missing Kotlin rejection");
} finally {
  fs.rmSync(scratch, { recursive: true, force: true });
}
