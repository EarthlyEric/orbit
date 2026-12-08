import fs from "node:fs";

const lock = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));
const rows = Object.entries(lock.packages)
  .filter(([location, pkg]) => location.includes("node_modules/") && !pkg.link)
  .map(([location, pkg]) => ({
    location, version: pkg.version, license: pkg.license ?? "UNKNOWN",
    development: !!pkg.dev, optional: !!pkg.optional,
    review: /(?:AGPL|LGPL|GPL|MPL|EPL|SSPL|RSAL|BUSL)/i.test(pkg.license ?? "") || !pkg.license,
  }));
fs.mkdirSync("docs/license-audit", { recursive: true });
fs.writeFileSync("docs/license-audit/npm.json", JSON.stringify(rows, null, 2) + "\n");
console.log(`${rows.length} third-party lockfile entries (including optional platforms); runtime ${rows.filter((r) => !r.development).length}; review ${rows.filter((r) => r.review).length}`);
for (const row of rows.filter((r) => r.review)) console.log(`${row.location}@${row.version}: ${row.license} (${row.development ? "development" : "runtime"})`);
