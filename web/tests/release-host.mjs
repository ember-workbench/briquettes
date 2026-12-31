import { execFile, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

export const ROOT = fileURLToPath(new URL('../../', import.meta.url));
const HOST_EXECUTABLE_ENV = 'BRIQUETTES_TEST_HOST_EXECUTABLE';
const HOST_PACKAGE = './web/tests/host';
const run = promisify(execFile);

// Build before the workers start so a cold Go cache does not count against server startup.
export default async function prepareReleaseHost() {
  const directory = await mkdtemp(join(tmpdir(), 'briquettes-release-host-'));
  const executable = join(directory, process.platform === 'win32' ? 'host.exe' : 'host');
  const removeBuild = () => rm(directory, { recursive: true, force: true });
  try {
    await run('go', ['build', '-o', executable, HOST_PACKAGE], { cwd: ROOT });
  } catch (error) {
    await removeBuild();
    throw error;
  }
  process.env[HOST_EXECUTABLE_ENV] = executable;
  return async () => {
    delete process.env[HOST_EXECUTABLE_ENV];
    await removeBuild();
  };
}

export async function releaseHost({ veneerURL } = {}) {
  const env = { ...process.env };
  if (veneerURL === undefined) {
    delete env.BRIQUETTES_TEST_VENEER_URL;
  } else {
    env.BRIQUETTES_TEST_VENEER_URL = veneerURL;
  }
  const executable = env[HOST_EXECUTABLE_ENV];
  const host = spawn(executable ?? 'go', executable ? [] : ['run', HOST_PACKAGE], {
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
