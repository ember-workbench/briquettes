import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { launchBrowser } from './browser-runtime.mjs';
import { waitForViteOrigin, stopViteServer } from './vite-test-server.mjs';

const TEST_TIMEOUT_MS = 120000;
const server = spawn(
  process.execPath,
  ['node_modules/vite/bin/vite.js', '--host', '127.0.0.1', '--port', '0'],
  {
    cwd: new URL('../', import.meta.url),
    env: { ...process.env, EMBROIDER_VITE_COMMAND: 'build' },
    stdio: ['ignore', 'pipe', 'inherit'],
  },
);
// waitForViteOrigin reports spawn errors; cleanup must settle for them too.
const stopped = once(server, 'exit').catch(() => {});
// Keep startup/build output visible in CI and continue draining stdout after ready.
server.stdout.on('data', (chunk) => process.stdout.write(chunk));
let browser;
try {
  console.log('Waiting for Ember test server (startup limit: ' + TEST_TIMEOUT_MS + 'ms)');
  const origin = await waitForViteOrigin(server, { timeoutMs: TEST_TIMEOUT_MS });
  console.log('Ember test server listening at ' + origin);
  browser = await launchBrowser();
  for (const viewport of [
    { width: 1440, height: 1000 },
    { width: 390, height: 844 },
  ]) {
    const page = await browser.newPage({ viewport });
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    page.on('console', (message) => {
      if (message.type() === 'error') {
        console.error(message.text());
      }
    });
    await page.goto(origin + 'tests/index.html', { timeout: TEST_TIMEOUT_MS });
    await page.waitForFunction(() => window.emberTestResults, null, { timeout: TEST_TIMEOUT_MS });
    const result = await page.evaluate(() => window.emberTestResults);
    console.log(
      'Ember browser tests at ' + viewport.width + 'px:',
      JSON.stringify(result.testCounts),
    );
    assert.equal(result.testCounts.failed, 0, 'Ember browser rendering tests pass');
    assert.ok(result.testCounts.passed > 0, 'Ember tests actually execute');
    assert.deepEqual(errors, [], 'no uncaught Ember browser errors');
    await page.close();
  }
} finally {
  try {
    await browser?.close();
  } finally {
    await stopViteServer(server, stopped);
  }
}
