import { resolve } from "node:path";
import { configDefaults, defineConfig } from "vitest/config";
import { sveltekit } from "@sveltejs/kit/vite";
import { parityRecorder } from "./plugin";

const root = resolve(import.meta.dirname, "../..");

export default defineConfig({
  root,
  plugins: [
    parityRecorder(),
    sveltekit({ alias: { $lib: "src/lib", "$lib/*": "src/lib/*" } }),
  ],
  test: {
    environment: "node",
    testTimeout: 60000,
    include: ["src/**/*.test.ts"],
    exclude: [
      ...configDefaults.exclude,
      "**/*.pg.test.ts",
      "src/lib/server/db/**",
      "src/lib/server/backup/**",
    ],
    env: {
      KEPT_ALLOW_PRIVATE_NETWORK: "true",
      DATABASE_URL: "",
      TZ: process.env.TZ ?? "UTC",
    },
  },
});
