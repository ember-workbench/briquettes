import { test as base } from 'playwright/test';
import { launchBrowser } from './browser-runtime.mjs';
import { releaseHost } from './release-host.mjs';

export const test = base.extend({
  host: [
    async ({}, use) => {
      const host = await releaseHost();
      try {
        await use(host);
      } finally {
        await host.stop();
      }
    },
    { scope: 'worker' },
  ],
  browser: [
    async ({}, use) => {
      const browser = await launchBrowser();
      try {
        await use(browser);
      } finally {
        await browser.close();
      }
    },
    { scope: 'worker' },
  ],
});
