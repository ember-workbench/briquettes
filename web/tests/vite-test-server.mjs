import { createInterface } from 'node:readline';
import { stripVTControlCharacters } from 'node:util';

const MAX_STARTUP_OUTPUT_CHARS = 8192;
const SHUTDOWN_TIMEOUT_MS = 5000;

// Vite prints its address after listen(). Read complete lines because pipe chunks
// may split the URL or its ANSI port styling, including on GitHub Actions.
export function waitForViteOrigin(server, { timeoutMs }) {
  return new Promise((resolve, reject) => {
    let output = '';
    const lines = createInterface({ input: server.stdout, crlfDelay: Infinity });
    const capture = (chunk) => {
      output = (output + chunk.toString()).slice(-MAX_STARTUP_OUTPUT_CHARS);
    };
    const failure = (reason, cause) =>
      new Error(
        'Ember test server ' +
          reason +
          '\nStartup stdout (tail):\n' +
          (stripVTControlCharacters(output) || '(no stdout)'),
        { cause },
      );
    const finish = (error, origin) => {
      clearTimeout(timer);
      server.stdout.off('data', capture);
      server.stdout.off('error', failed);
      server.off('error', failed);
      server.off('close', exited);
      lines.off('line', address);
      lines.close();
      if (error) {
        reject(error);
      } else {
        resolve(origin);
      }
    };
    const address = (line) => {
      const match = stripVTControlCharacters(line).match(/http:\/\/127\.0\.0\.1:\d+\//);
      if (match) {
        finish(null, match[0]);
      }
    };
    const exited = (code, signal) => finish(failure(`exited (code=${code}, signal=${signal})`));
    const failed = (error) => finish(failure('failed to start: ' + error.message, error));
    const timer = setTimeout(
      () => finish(failure(`startup timed out after ${timeoutMs}ms`)),
      timeoutMs,
    );
    server.stdout.on('data', capture);
    server.stdout.once('error', failed);
    server.once('error', failed);
    server.once('close', exited);
    lines.on('line', address);
  });
}

// Callers register stopped before waiting for readiness, including spawn failures.
export async function stopViteServer(server, stopped) {
  server.kill('SIGTERM');
  const timer = setTimeout(() => server.kill('SIGKILL'), SHUTDOWN_TIMEOUT_MS);
  try {
    await stopped;
  } finally {
    clearTimeout(timer);
  }
}
