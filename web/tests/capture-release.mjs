import { releaseHost } from './release-host.mjs';
const host = await releaseHost();
try {
  process.env.PARITY_ORIGIN = host.origin;
  process.env.PARITY_LABEL = 'after-ember';
  await import('./capture-parity.mjs');
} finally {
  await host.stop();
}
