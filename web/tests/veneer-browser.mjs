import { once } from 'node:events';
import { createSidecar } from '@veneer-ts/ssr';
import { expect } from 'playwright/test';

import { render } from '../dist-ssr/ssr.mjs';
import { test } from './release-browser-test.mjs';
import { releaseHost } from './release-host.mjs';
import { installFixture } from './workspace-fixture.mjs';

function stopSidecar(sidecar) {
  return new Promise((resolve, reject) => {
    sidecar.close((error) => (error ? reject(error) : resolve()));
  });
}

async function captureWorkspace(page, testInfo, name) {
  await page.evaluate(() => document.fonts.ready);
  const path = testInfo.outputPath(`${name}.png`);
  await page.screenshot({ path, fullPage: true, animations: 'disabled' });
  await testInfo.attach(name, { path, contentType: 'image/png' });
}

test('Workspace controls work with Veneer, during a sidecar outage, and without Veneer', async ({ page }, testInfo) => {
  page.setDefaultTimeout(8000);
  const sidecar = createSidecar({ render });
  const ready = once(sidecar, 'listening');
  sidecar.listen(0, '127.0.0.1');
  await ready;

  let host;
  let browserOnlyHost;
  try {
    host = await releaseHost({ veneerURL: `http://127.0.0.1:${sidecar.address().port}` });
    const { item } = await installFixture(page);
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));

    const rendered = await page.goto(host.origin + '/work-items');
    expect(rendered.status()).toBe(200);
    expect(rendered.headers()['cache-control']).toBe('private, no-store');
    expect(await rendered.text()).toMatch(/<h1[^>]*>Work in motion/);

    const card = page.locator('.work-card').filter({ hasText: item.title });
    await expect(card).toBeVisible();
    await expect(page.locator('#root .app-shell')).toHaveCount(1);
    await page.getByRole('radio', { name: /^Completed\b/ }).click();
    await expect(card).toHaveCount(0);
    await page.getByRole('radio', { name: /^Open\b/ }).click();
    await expect(card).toBeVisible();
    await captureWorkspace(page, testInfo, 'with-veneer');

    await stopSidecar(sidecar);
    const fallback = await page.reload();
    expect(fallback.status()).toBe(200);
    expect(await fallback.text()).toContain('<div id="root"></div>');
    await expect(card).toBeVisible();
    await expect(page.locator('#root .app-shell')).toHaveCount(1);
    await page.getByRole('radio', { name: /^Completed\b/ }).click();
    await expect(card).toHaveCount(0);

    browserOnlyHost = await releaseHost({ veneerURL: '' });
    const browserOnly = await page.goto(browserOnlyHost.origin + '/work-items');
    expect(browserOnly.status()).toBe(200);
    expect(await browserOnly.text()).toContain('<div id="root"></div>');
    await expect(card).toBeVisible();
    await expect(page.locator('#root .app-shell')).toHaveCount(1);
    await captureWorkspace(page, testInfo, 'without-veneer');
    await page.getByRole('radio', { name: /^Completed\b/ }).click();
    await expect(card).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    try {
      await Promise.all([host?.stop(), browserOnlyHost?.stop()]);
    } finally {
      if (sidecar.listening) await stopSidecar(sidecar);
    }
  }
});
