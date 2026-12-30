import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createInterface } from 'node:readline';
export const ROOT = new URL('../../', import.meta.url).pathname;
export async function releaseHost({ veneerURL } = {}) {
  const env = { ...process.env };
  if (veneerURL === undefined) {
    delete env.BRIQUETTES_TEST_VENEER_URL;
  } else {
    env.BRIQUETTES_TEST_VENEER_URL = veneerURL;
  }
  const host = spawn('go', ['run', './web/tests/host'], {
    cwd: ROOT,
    env,
    stdio: ['pipe', 'pipe', 'inherit'],
  });
  const lines = createInterface({ input: host.stdout });
  const stopped = once(host, 'exit');
  let timer;
  const stop = async () => {
    host.stdin.end();
    await stopped;
    lines.close();
  };
  try {
    const [origin] = await Promise.race([
      once(lines, 'line'),
      stopped.then(([code]) => {
        throw new Error('Go release host exited: ' + code);
      }),
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('Go release host startup timeout')), 30000);
      }),
    ]);
    return { origin, stop };
  } catch (error) {
    host.kill('SIGTERM');
    await stopped.catch(() => {});
    lines.close();
    throw error;
  } finally {
    clearTimeout(timer);
  }
}
