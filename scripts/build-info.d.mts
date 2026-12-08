export interface OrbitBuildInfo {
  channel: "release" | "nightly" | "debug";
  baseVersion: string;
  commit: string;
  version: string;
}
export function displayVersion(info: Omit<OrbitBuildInfo, "version">): string;
export function resolveBuildInfo(env?: Record<string, string | undefined>): OrbitBuildInfo;
