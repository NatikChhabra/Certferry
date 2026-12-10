import { defineConfig } from "@playwright/test";

// SITE_URL points the same tests at a preview or prod URL. Default: serve ../../site locally.
const url = process.env.SITE_URL || "http://127.0.0.1:4173";

export default defineConfig({
  testDir: ".",
  testMatch: /.*\.spec\.mjs/,
  timeout: 30000,
  retries: process.env.CI ? 1 : 0,
  reporter: [["list"]],
  snapshotPathTemplate: "{testDir}/__snapshots__/{testFileName}/{arg}{ext}",
  expect: { toHaveScreenshot: { maxDiffPixelRatio: 0.02, animations: "disabled" } },
  use: { baseURL: url, trace: "off", launchOptions: { executablePath: process.env.CHROMIUM_PATH || undefined } },
  webServer: process.env.SITE_URL
    ? undefined
    : { command: "node serve.mjs", url, reuseExistingServer: !process.env.CI, timeout: 15000 },
});
