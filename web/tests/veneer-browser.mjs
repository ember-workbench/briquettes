import { once } from 'node:events';
import { createSidecar } from '@veneer-ts/ssr';
import { pw } from '@harnessed-ts/playwright';
import { expect } from 'playwright/test';

import { render } from '../dist-ssr/ssr.mjs';
import { test as releaseTest } from './release-browser-test.mjs';
import { releaseHost } from './release-host.mjs';
import { WorkFilterHarness } from './work-filter.harness.ts';
import { detail, installFixture } from './workspace-fixture.mjs';

const conversationPath = '/work-items/work-1/conversations/owner-1';
const latestTurnText = 'The server includes the conversation transcript.';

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

async function expectServerNode(locator) {
  expect(
    await locator.evaluate((element) => window.serverNodes.has(element)),
    String(locator),
  ).toBe(true);
}

function markup(html) {
  return html
    .replace(/<!--%[^%]*%-->/g, '')
    .split('<script type="application/json" id="veneer-state">', 1)[0];
}

const initialReads = new Set([
  '/api/auth/session',
  '/api/work-items',
  '/api/repositories',
  '/api/teams',
  '/api/agents',
  '/api/sandbox-templates',
]);

const test = releaseTest.extend({
  sidecar: async ({}, use) => {
    const sidecar = createSidecar({ render });
    const ready = once(sidecar, 'listening');
    sidecar.listen(0, '127.0.0.1');
    await ready;
    try {
      await use(sidecar);
    } finally {
      if (sidecar.listening) {
        await stopSidecar(sidecar);
      }
    }
  },

  workspace: async ({ page }, use) => {
    page.setDefaultTimeout(8000);
    const { item, calls } = await installFixture(page, { conversationPage: olderHistory });
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.addInitScript(rememberServerNodes);
    const card = page.locator('.work-card').filter({ hasText: item.title });
    await use({ page, card, calls, filter: new WorkFilterHarness(pw(page)) });
    expect(errors).toEqual([]);
  },
});

function rememberServerNodes() {
  document.addEventListener('readystatechange', () => {
    if (document.readyState === 'interactive') {
      window.serverNodes = new WeakSet(document.querySelectorAll('#root *'));
    }
  });
}

function expectNoInitialReads(calls) {
  expect(calls.filter((call) => initialReads.has(call.path))).toEqual([]);
}

async function checkFilter({ page, card, filter }) {
  await expect(card).toBeVisible();
  await expect(page.locator('#root .app-shell')).toHaveCount(1);
  await filter.showCompleted();
  await expect(card).toHaveCount(0);
  await filter.showOpen();
  await expect(card).toBeVisible();
}

async function checkRenderedList(origin, workspace) {
  const { page } = workspace;
  const rendered = await page.goto(origin + '/');
  expect(rendered.status()).toBe(200);
  expect(new URL(rendered.url()).pathname).toBe('/work-items');
  expect(rendered.headers()['cache-control']).toBe('private, no-store');
  const html = markup(await rendered.text());
  expect(html).toMatch(/<h1[^>]*>Work in motion/);
  expect(html).toMatch(/class="[^"]*work-card[^"]*".*Fix worker recovery/s);
  await checkFilter(workspace);
  await expectServerNode(page.locator('#root .app-shell'));
  await expectServerNode(page.getByRole('radio', { name: /^Completed\b/ }));
  await expect(page).toHaveTitle('Work items · Briquettes');
}

function cataloguePages(page) {
  return [
    [
      '/work-items/new',
      /<option[^>]*selected[^>]*>briquettes — Delivery<\/option>/,
      page.getByRole('button', { name: 'Create work item' }),
    ],
    [
      '/agents',
      />Atlas Research<\/a>/,
      page.getByRole('link', { name: 'Atlas Research', exact: true }),
    ],
    ['/teams', />Delivery<\/a>/, page.getByRole('link', { name: 'Delivery', exact: true })],
    ['/repositories', /Agent team for briquettes/, page.getByText('briquettes', { exact: true })],
  ];
}

async function checkRenderedPages(origin, page) {
  for (const [path, content, control] of cataloguePages(page)) {
    const result = await page.goto(origin + path);
    expect(result.status(), path).toBe(200);
    expect(markup(await result.text()), path).toMatch(content);
    await expect(control).toBeVisible();
    await expectServerNode(control);
    if (path === '/work-items/new') {
      await expectServerNode(page.getByRole('textbox', { name: 'Title', exact: true }));
    }
  }
}

async function checkBrowserList(origin, workspace) {
  const response = await workspace.page.goto(origin + '/work-items');
  expect(response.status()).toBe(200);
  expect(await response.text()).toContain('<div id="root"></div>');
  await checkFilter(workspace);
}

function observeRenders(sidecar) {
  const messages = [];
  sidecar.on('request', (incoming) => {
    if (incoming.url !== '/render') {
      return;
    }
    const chunks = [];
    incoming.on('data', (chunk) => chunks.push(chunk));
    incoming.on('end', () => {
      messages.push({ headers: incoming.headers, body: Buffer.concat(chunks).toString() });
    });
  });
  return messages;
}

test('Go sends language preferences to Veneer without browser credentials', async ({
  request,
  sidecar,
}) => {
  const host = await releaseHost({ veneerURL: `http://127.0.0.1:${sidecar.address().port}` });
  const messages = observeRenders(sidecar);
  try {
    const response = await request.get(host.origin + '/work-items', {
      headers: {
        'Accept-Language': 'fr-CA',
        Authorization: 'Bearer fixture-browser-token',
        Cookie: 'session=fixture-browser-cookie',
      },
    });
    expect(response.status()).toBe(200);
    expect(response.headers()['cache-control']).toBe('private, no-store');
    expect(messages).toHaveLength(1);
    expect(JSON.parse(messages[0].body).headers).toEqual({ 'accept-language': 'fr-CA' });
    expect(JSON.stringify(messages).includes('fixture-browser-')).toBe(false);
  } finally {
    await host.stop();
  }
});

test('Veneer reports readiness on the private health endpoint', async ({ request, sidecar }) => {
  const response = await request.get(`http://127.0.0.1:${sidecar.address().port}/health`);
  expect(response.status()).toBe(200);
  expect(await response.text()).toBe('ok');
});

test('Workspace rehydrates and stays interactive during a sidecar outage', async ({
  workspace,
  sidecar,
}, testInfo) => {
  const veneerURL = `http://127.0.0.1:${sidecar.address().port}`;
  const host = await releaseHost({ veneerURL });
  try {
    await checkRenderedList(host.origin, workspace);
    await captureWorkspace(workspace.page, testInfo, 'with-veneer');
    expectNoInitialReads(workspace.calls);
    await checkRenderedPages(host.origin, workspace.page);
    expectNoInitialReads(workspace.calls);
    await stopSidecar(sidecar);
    await checkBrowserList(host.origin, workspace);
    expectNoInitialReads(workspace.calls);
  } finally {
    await host.stop();
  }
});

test.describe('Mobile Workspace', () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test('drawer links navigate without loading a new document', async ({ workspace, sidecar }) => {
    const { page } = workspace;
    const host = await releaseHost({ veneerURL: `http://127.0.0.1:${sidecar.address().port}` });
    const renders = observeRenders(sidecar);
    const documents = [];
    page.on('request', (request) => {
      if (request.resourceType() === 'document') {
        documents.push(new URL(request.url()).pathname);
      }
    });
    try {
      await page.goto(host.origin + '/work-items');
      const trigger = page.getByRole('button', { name: 'Open navigation' });
      const drawer = page.getByRole('dialog', { name: 'Workspace navigation' });
      for (const [label, path] of [
        ['Agents', '/agents'],
        ['Work items', '/work-items'],
      ]) {
        await trigger.tap();
        await drawer.getByRole('link', { name: label }).tap();
        await expect(page).toHaveURL(host.origin + path);
        expect(documents).toEqual(['/work-items']);
        expect(renders).toHaveLength(1);
        await expect(drawer).toBeHidden();
        await expect(trigger).toBeFocused();
      }
      await trigger.tap();
      await drawer.getByRole('link', { name: 'Briquettes home' }).tap();
      await expect(drawer).toBeVisible();
      await drawer.getByRole('button', { name: 'Close navigation' }).tap();
      await expect(drawer).toBeHidden();
      await expect(trigger).toBeFocused();
      expect(documents).toEqual(['/work-items']);
      expect(renders).toHaveLength(1);

      const response = await page.reload();
      expect(markup(await response.text())).toMatch(/<h1[^>]*>Work in motion/);
      expect(documents).toEqual(['/work-items', '/work-items']);
      expect(renders).toHaveLength(2);
    } finally {
      await host.stop();
    }
  });
});

test('Workspace controls work without Veneer', async ({ workspace }, testInfo) => {
  const host = await releaseHost({ veneerURL: '' });
  try {
    await checkBrowserList(host.origin, workspace);
    await captureWorkspace(workspace.page, testInfo, 'without-veneer');
  } finally {
    await host.stop();
  }
});

test('Workspace detail links render their content and reuse it in Ember', async ({
  workspace,
  sidecar,
}) => {
  const host = await releaseHost({ veneerURL: `http://127.0.0.1:${sidecar.address().port}` });
  try {
    await checkDetailLinks(host.origin, workspace);
    await checkDeferredHistory(host.origin, workspace, '/work-items/work-1', 'Loading activity');
    await checkDeferredHistory(host.origin, workspace, conversationPath, 'Loading conversation');
    await checkConversationHistory(workspace.page, workspace.calls);
  } finally {
    await host.stop();
  }
});

function detailLinks() {
  return [
    [`${conversationPath}/turns/older-turn`, 'The server includes the selected older turn.'],
    ['/agents/33333333-3333-4333-8333-333333333333', 'Atlas Research'],
    ['/teams/11111111-1111-4111-8111-111111111111', 'Delivery team configuration'],
  ];
}

async function checkDetailLinks(origin, { page, calls }) {
  for (const [path, text] of detailLinks()) {
    calls.length = 0;
    const result = await page.goto(origin + path);
    const html = markup(await result.text());
    expect(result.status(), path).toBe(200);
    expect(html, path).toContain(text);
    expect(result.headers()['cache-control'], path).toBe('private, no-store');
    const content = page.getByRole('main').getByText(text, { exact: true }).first();
    await expect(content).toBeVisible();
    await expectServerNode(content);
    expect(calls, path).toEqual([]);
  }
}

async function checkDeferredHistory(origin, { page, calls }, path, loadingText) {
  const firstPage = new URL(`/api${conversationPath}?page_token=`, origin).href;
  const history = Promise.withResolvers();
  const waitForHistory = async (route) => {
    await history.promise;
    await route.fallback();
  };
  await page.route(firstPage, waitForHistory);
  calls.length = 0;
  try {
    const result = await page.goto(origin + path);
    const document = await result.text();
    expect(result.status(), path).toBe(200);
    expect(result.headers()['cache-control'], path).toBe('private, no-store');
    expect(markup(document).includes(loadingText), path).toBe(true);
    expect(document.includes(latestTurnText), path).toBe(false);
    const heading = page.getByRole('heading', { name: 'Fix worker recovery', exact: true });
    await expect(heading).toBeVisible();
    await expectServerNode(heading);
    await expect(page.getByText(loadingText, { exact: false })).toBeVisible();
    history.resolve();
    await expect(page.getByText(latestTurnText, { exact: false }).first()).toBeVisible();
    expect(calls, path).toEqual([
      { path: `/api${conversationPath}`, search: '?page_token=', method: 'GET', body: null },
    ]);
    await expectServerNode(heading);
  } finally {
    history.resolve();
    await page.unroute(firstPage, waitForHistory);
  }
}

function olderHistory(url) {
  const older = detail('owner-1');
  if (url.searchParams.get('page_token') === '') {
    older.next_page_token = 'older-page';
    older.tasks[0].entries.at(-1).text =
      `${latestTurnText}\n\n[Reference](https://example.com/reference) [Unsafe link](javascript:void(0))`;
  } else if (url.searchParams.get('page_token') === 'older-page') {
    older.tasks[0].id = 'next-page-turn';
  }
  return older;
}

async function checkConversationHistory(page, calls) {
  const transcript = page.getByRole('region', { name: 'Conversation transcript' });
  await expect(transcript.getByRole('link', { name: 'Reference' })).toHaveAttribute(
    'href',
    'https://example.com/reference',
  );
  await expect(transcript.locator('a[href^="javascript:"]')).toHaveCount(0);
  await expect(page.locator('#task-next-page-turn')).toHaveCount(0);
  calls.length = 0;
  await page.getByRole('button', { name: 'Load more turns', exact: true }).click();
  await expect(page.locator('#task-next-page-turn')).toBeAttached();
  expect(calls).toEqual([
    { path: `/api${conversationPath}`, search: '?page_token=older-page', method: 'GET', body: null },
  ]);
  await expect(page.getByText(latestTurnText, { exact: true })).toBeVisible();
}
