import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { test } from 'node:test';
import { waitForViteOrigin, stopViteServer } from './vite-test-server.mjs';

async function withServer(script, check) {
  const server = spawn(process.execPath, ['--input-type=module', '-e', script], {
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  const stopped = once(server, 'exit');
  try {
    await check(server);
  } finally {
    await stopViteServer(server, stopped);
  }
}

test('recognizes a colored Vite address split across stdout writes', async () => {
  await withServer(
    `
    process.stdout.write('  Local: \\x1b[36mhttp://127.0.0.1:\\x1b[');
    setTimeout(() => process.stdout.write('1m45678\\x1b[22m/\\x1b[39m\\n'), 50);
  `,
    async (server) => {
      assert.equal(await waitForViteOrigin(server, { timeoutMs: 1000 }), 'http://127.0.0.1:45678/');
    },
  );
});

test('recognizes an uncolored Vite address', async () => {
  await withServer(`console.log('  Local: http://127.0.0.1:43210/');`, async (server) => {
    assert.equal(await waitForViteOrigin(server, { timeoutMs: 1000 }), 'http://127.0.0.1:43210/');
  });
});

test('an early exit reports its code and startup output', async () => {
  await withServer(
    `console.log('Build failed: invalid test entry'); process.exitCode = 17;`,
    async (server) => {
      await assert.rejects(waitForViteOrigin(server, { timeoutMs: 1000 }), (error) => {
        assert.match(error.message, /exited \(code=17, signal=null\)/);
        assert.match(error.message, /Build failed: invalid test entry/);
        return true;
      });
    },
  );
});

test('a live server without a ready address times out with startup diagnostics', async () => {
  await withServer(
    `console.log('Building test entry'); setInterval(() => {}, 1000);`,
    async (server) => {
      await assert.rejects(waitForViteOrigin(server, { timeoutMs: 1000 }), (error) => {
        assert.match(error.message, /startup timed out after 1000ms/);
        assert.match(error.message, /Building test entry/);
        return true;
      });
    },
  );
});
