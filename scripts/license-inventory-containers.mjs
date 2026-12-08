import fs from "node:fs";
import { execFileSync } from "node:child_process";

// Inspect existing M0 test containers only. Never pull images, read env or inspect volumes.
const run = (...args) => execFileSync("wsl", ["-d", "Ubuntu", "--", "docker", ...args], { encoding: "utf8" }).trim();
const rows = [];
for (const role of ["api", "console", "caddy", "redis", "db"]) {
  const container = `orbit-m0-check-${role}-1`;
  const imageId = run("inspect", "--format", "{{.Image}}", container);
  const tag = run("inspect", "--format", "{{.Config.Image}}", container);
  const digests = JSON.parse(run("image", "inspect", "--format", "{{json .RepoDigests}}", imageId));
  const row = { role, tag, imageId, digests };
  if (role !== "db") {
    const metadata = run("exec", container, "cat", "/lib/apk/db/installed");
    row.packages = metadata.split(/\r?\n\r?\n/).filter(Boolean).map((block) => {
      const field = (key) => block.split(/\r?\n/).find((line) => line.startsWith(`${key}:`))?.slice(2);
      return { name: field("P"), version: field("V"), license: field("L") ?? "UNKNOWN" };
    });
  } else {
    row.copyrightEvidence = [];
    for (const component of ["postgresql-17-postgis-3", "libgeos-c1v5"]) {
      const text = run("exec", container, "cat", `/usr/share/doc/${component}/copyright`);
      row.copyrightEvidence.push({ component, declarations: [...new Set(text.split(/\r?\n/).filter((line) => line.startsWith("License:")))] });
    }
    row.scope = "Selected PostGIS/GEOS copyright records; NOT a complete Debian image SBOM";
  }
  rows.push(row);
}
fs.mkdirSync("docs/license-audit", { recursive: true });
fs.writeFileSync("docs/license-audit/containers.json", JSON.stringify(rows, null, 2) + "\n");
console.log("Inventoried 5 existing images: Alpine package licenses and selected DB copyright evidence; no pull performed");
