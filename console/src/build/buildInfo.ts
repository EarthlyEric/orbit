// Build identity injected by vite.config.ts (ADR 0028).
declare const __ORBIT_BUILD__: BuildInfo;

export type BuildChannel = "release" | "nightly" | "debug";

export interface BuildInfo {
  channel: BuildChannel;
  baseVersion: string;
  commit: string;
  /** e.g. 0.4.0-release, 0.4.0-nightly-1a2b3c4, 0.4.0-debug */
  version: string;
}

export const CURRENT_BUILD: BuildInfo = __ORBIT_BUILD__;

export interface ServerBuild {
  version: string;
  channel: BuildChannel;
  commit: string | null;
}

const CHANNELS = new Set<string>(["release", "nightly", "debug"]);
const COMMIT = /^[0-9a-f]{40}$/;

/** Reads only the build fields of public discovery; returns null when they are malformed. */
export function parseServerBuild(body: unknown): ServerBuild | null {
  if (typeof body !== "object" || body === null) return null;
  const record = body as Record<string, unknown>;
  const { server_version: version, build_channel: channel, build_commit: commit } = record;
  if (typeof version !== "string" || version.length === 0 || version.length > 80) return null;
  if (typeof channel !== "string" || !CHANNELS.has(channel)) return null;
  if (commit !== undefined && (typeof commit !== "string" || !COMMIT.test(commit))) return null;
  return { version, channel: channel as BuildChannel, commit: typeof commit === "string" ? commit : null };
}

/**
 * Release and nightly Consoles only work against a server built from the same channel and commit.
 * Local debug builds skip the check. This is a compatibility gate, not an authorization control.
 */
export function isBuildCompatible(client: BuildInfo, server: ServerBuild): boolean {
  if (client.channel === "debug") return true;
  return server.channel === client.channel && server.commit === client.commit;
}
