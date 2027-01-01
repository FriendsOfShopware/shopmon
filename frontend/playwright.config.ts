import { defineConfig, devices } from "@playwright/test";

// Minimal local typing for env access — the root tsconfig targets the browser
// (Vite types) and does not pull in @types/node, so `process` is otherwise
// untyped here. Scoped to this file to avoid clobbering Vite's import.meta.env.
declare const process: { env: Record<string, string | undefined> };

const BASE_URL = process.env.E2E_BASE_URL ?? "http://localhost:3000";

export default defineConfig({
  testDir: "./e2e",
  // Generated auth state lives here; ignored by git.
  outputDir: "./e2e/.output",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 1,
  // Cap concurrency: the API session endpoint is shared across workers, and too
  // many parallel cold-session loads can race the router's auth guard.
  workers: process.env.CI ? 2 : 4,
  reporter: process.env.CI ? [["github"], ["html", { open: "never" }]] : "list",

  use: {
    baseURL: BASE_URL,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
  },

  projects: [
    // Authenticates once and saves storage state for the authenticated projects.
    { name: "setup", testMatch: /auth\.setup\.ts/ },

    {
      name: "chromium",
      use: {
        ...devices["Desktop Chrome"],
        storageState: "e2e/.auth/user.json",
      },
      dependencies: ["setup"],
      // Public + authenticated specs. Auth-less flows opt out of storageState per-file.
      testIgnore: /auth\.setup\.ts/,
    },
  ],

  webServer: [
    {
      // In CI, serve the prebuilt dist/ bundle via vite preview to avoid on-demand
      // SFC/Tailwind compilation during tests. Locally, reuse or start the dev server.
      command: process.env.CI
        ? "SHOPMON_API_URL=http://127.0.0.1:5789 npx vite preview --port 3000 --host --strictPort"
        : "npm run dev",
      url: BASE_URL,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
    },
    {
      // The shop that the onboarding test connects.
      command: "node e2e/support/fake-shop.mjs",
      url: "http://127.0.0.1:3890",
      reuseExistingServer: !process.env.CI,
    },
  ],
});
