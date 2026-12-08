// Resolves the Orbit build identity for the Console build (ADR 0028).
// CI stamps ORBIT_BUILD_CHANNEL / ORBIT_BASE_VERSION / ORBIT_BUILD_COMMIT; a local build with
// none of them set is a debug build of the latest release tag (or the VERSION file).
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const SEMVER = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
const COMMIT = /^[0-9a-f]{40}$/;
const CHANNELS = new Set(["release", "nightly", "debug"]);
const ROOT = fileURLToPath(new URL("..", import.meta.url));

function latestReleaseTag() {
  try {
    const tag = execFileSync("git", ["describe", "--tags", "--abbrev=0", "--match", "v[0-9]*.[0-9]*.[0-9]*"], {
      cwd: ROOT, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"],
    }).trim().replace(/^v/, "");
    return SEMVER.test(tag) ? tag : null;
  } catch {
    return null;
  }
}

function versionFile() {
  return readFileSync(new URL("../VERSION", import.meta.url), "utf8").trim();
}

export function displayVersion({ channel, baseVersion, commit }) {
  if (channel === "release") return `${baseVersion}-release`;
  if (channel === "nightly") return `${baseVersion}-nightly-${commit.slice(0, 7)}`;
  return `${baseVersion}-debug`;
}

export function resolveBuildInfo(env = process.env) {
  const channel = env.ORBIT_BUILD_CHANNEL?.trim() || "debug";
  const baseVersion = env.ORBIT_BASE_VERSION?.trim() || latestReleaseTag() || versionFile();
  const commit = channel === "debug" ? "" : (env.ORBIT_BUILD_COMMIT?.trim() ?? "");
  if (!CHANNELS.has(channel)) throw new Error(`ORBIT_BUILD_CHANNEL must be release, nightly or debug`);
  if (!SEMVER.test(baseVersion)) throw new Error(`Orbit base version must be MAJOR.MINOR.PATCH, got "${baseVersion}"`);
  if (channel !== "debug" && !COMMIT.test(commit)) {
    throw new Error("release and nightly builds require ORBIT_BUILD_COMMIT to be a full lowercase commit SHA");
  }
  return { channel, baseVersion, commit, version: displayVersion({ channel, baseVersion, commit }) };
}
