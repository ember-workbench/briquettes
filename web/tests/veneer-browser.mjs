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

function markup(html) {
  return html.split('<script type="application/json" id="veneer-state">', 1)[0];
}

const initialReads = new Set([
  '/api/auth/session',
  '/api/work-items',
  '/api/repositories',
  '/api/teams',
  '/api/agents',
  '/api/sandbox-templates',
]);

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
    const { item, calls } = await installFixture(page);
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));

    const rendered = await page.goto(host.origin + '/');
    expect(rendered.status()).toBe(200);
    expect(new URL(rendered.url()).pathname).toBe('/work-items');
    expect(rendered.headers()['cache-control']).toBe('private, no-store');
    const html = markup(await rendered.text());
    expect(html).toMatch(/<h1[^>]*>Work in motion/);
    expect(html).toMatch(/class="[^"]*work-card[^"]*"[\s\S]*Fix worker recovery/);

    const card = page.locator('.work-card').filter({ hasText: item.title });
    await expect(card).toBeVisible();
    await expect(page.locator('#root .app-shell')).toHaveCount(1);
    await page.getByRole('radio', { name: /^Completed\b/ }).click();
    await expect(card).toHaveCount(0);
    await page.getByRole('radio', { name: /^Open\b/ }).click();
    await expect(card).toBeVisible();
    await captureWorkspace(page, testInfo, 'with-veneer');
    expect(calls.filter((call) => initialReads.has(call.path))).toEqual([]);

    const pages = [
      ['/work-items/new', /<option[^>]*selected[^>]*>briquettes — Delivery<\/option>/, page.getByRole('button', { name: 'Create work item' })],
      ['/agents', />Atlas Research<\/a>/, page.getByRole('link', { name: 'Atlas Research', exact: true })],
      ['/teams', />Delivery<\/a>/, page.getByRole('link', { name: 'Delivery', exact: true })],
      ['/repositories', /Agent team for briquettes/, page.getByText('briquettes', { exact: true })],
    ];
    for (const [path, content, control] of pages) {
      const result = await page.goto(host.origin + path);
      expect(result.status(), path).toBe(200);
      expect(markup(await result.text()), path).toMatch(content);
      await expect(control).toBeVisible();
    }
    expect(calls.filter((call) => initialReads.has(call.path))).toEqual([]);

    await stopSidecar(sidecar);
    const fallback = await page.goto(host.origin + '/work-items');
    expect(fallback.status()).toBe(200);
    expect(await fallback.text()).toContain('<div id="root"></div>');
    await expect(card).toBeVisible();
    await expect(page.locator('#root .app-shell')).toHaveCount(1);
    await page.getByRole('radio', { name: /^Completed\b/ }).click();
    await expect(card).toHaveCount(0);
    expect(calls.filter((call) => initialReads.has(call.path))).toEqual([]);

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
