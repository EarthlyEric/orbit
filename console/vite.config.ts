import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import { resolveBuildInfo } from "../scripts/build-info.mjs";

// Build identity is fixed at build time and compared with the server's discovery (ADR 0028).
const build = resolveBuildInfo();

export default defineConfig({
  plugins: [react()],
  base: "./",
  define: { __ORBIT_BUILD__: JSON.stringify(build) },
  test: { environment: "jsdom", setupFiles: "./src/test-setup.ts" },
});
