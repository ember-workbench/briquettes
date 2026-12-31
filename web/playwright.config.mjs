import { fileURLToPath } from 'node:url';
import { defineConfig } from 'playwright/test';

const reportFile =
  process.env.PLAYWRIGHT_JSON_OUTPUT_FILE ??
  fileURLToPath(new URL('./test-results/playwright.json', import.meta.url));
const TEST_TIMEOUT_MS = 120000;

export default defineConfig({
  testDir: './tests',
  globalSetup: './tests/release-host.mjs',
  testMatch: [
    '**/run-browser.mjs',
    '**/agent-profiles.mjs',
    '**/team-configuration.mjs',
    '**/veneer-browser.mjs',
  ],
  outputDir: './test-results/playwright',
  workers: 1,
  timeout: TEST_TIMEOUT_MS,
  use: { screenshot: { mode: 'only-on-failure', fullPage: true } },
  reporter: [
    ['json', { outputFile: reportFile }],
    ['./tests/report-location.mjs', { reportFile }],
  ],
});
