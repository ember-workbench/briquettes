import assert from 'node:assert/strict';
import AxeBuilder from '@axe-core/playwright';
import { spawn } from 'node:child_process';
import { ROOT } from './release-host.mjs';
import { once } from 'node:events';
import { readdir, readFile } from 'node:fs/promises';
import { relative, join } from 'node:path';
import { expect } from 'playwright/test';

import { test as browserTest } from './release-browser-test.mjs';
import { waitForViteOrigin, stopViteServer } from './vite-test-server.mjs';
import { installFixture, detail } from './workspace-fixture.mjs';
import { installAgentFixture, agentProfile, AGENT_ID } from './agent-fixture.mjs';

const PROXY_STARTUP_TIMEOUT_MS = 30000;
const PROXY_READ_TIMEOUT_MS = 5000;
const PAGE_TIMEOUT_MS = 8000;
const test = browserTest.extend({
  page: async ({ page }, use) => {
    const errors = [];
    page.setDefaultTimeout(PAGE_TIMEOUT_MS);
    page.on('pageerror', (error) => errors.push(error.message));
    await use(page);
    assert.deepEqual(errors, [], 'browser runtime errors');
  },
});

test.use({
  viewport: { width: 1440, height: 1000 },
  locale: 'en-US',
  timezoneId: 'UTC',
});

let origin;
test.beforeAll(({ host }) => {
  origin = host.origin;
});
function appearance(page) {
  return {
    root: page.locator('html'),
    control: page.getByRole('group', { name: 'Appearance' }),
    dark: page.getByRole('button', { name: 'Use the dark theme', exact: true }),
    light: page.getByRole('button', { name: 'Use the light theme', exact: true }),
    system: page.getByRole('button', { name: 'Use system theme', exact: true }),
  };
}
function workspaceBrand(page) {
  const link = page.getByRole('link', { name: 'Briquettes home', exact: true });
  const mark = link.locator('img');
  return {
    link,
    async compareMark(designURL) {
      await mark.waitFor();
      assert.equal(await mark.getAttribute('alt'), '');
      return mark.evaluate(async (image, url) => {
        const design = new Image();
        design.src = url;
        await Promise.all([image.decode(), design.decode()]);

        const { width, height } = image;
        const canvas = document.createElement('canvas');
        canvas.width = width;
        canvas.height = height;
        const context = canvas.getContext('2d', { willReadFrequently: true });
        const pixels = (source) => {
          context.clearRect(0, 0, width, height);
          context.drawImage(source, 0, 0, width, height);
          return new Uint32Array(context.getImageData(0, 0, width, height).data.buffer);
        };
        const expected = pixels(design);
        const actual = pixels(image);
        const different = actual.reduce((count, pixel, i) => count + Number(pixel !== expected[i]), 0);
        return different / actual.length;
      }, designURL);
    },
  };
}
function workItemStatus(page) {
  const open = page.getByRole('button', { name: 'Work item status: Open' });
  const status = page.getByTestId('work-item-status');
  const control = page.getByTestId('work-item-status-control');
  return {
    open,
    box: () => status.boundingBox(),
    result: (label) => status.filter({ hasText: label }),
    async select(label) {
      await open.click();
      await control.getByRole('button', { name: label, exact: true }).click();
      return page.getByRole('dialog');
    },
  };
}
test.describe('Workspace', () => {
  test('production Work items keep the approved card counts in both themes', async ({ page }) => {
    const { item } = await installFixture(page);
    const items = [item, ...['Keep draft replies', 'Add a CSV export', 'Review build logs'].map(
      (title, index) => ({ ...item, id: `work-${index + 2}`, title }),
    )];
    await page.route('**/api/work-items', (route) => route.fulfill({ json: { items } }));
    await page.goto(origin + '/work-items');
    const cards = page.locator('.work-card');
    await expect(cards).toHaveCount(items.length);
    await page.evaluate(() => document.fonts.ready);

    const widths = [
      [320, 1], [390, 1], [760, 2], [761, 1], [900, 1], [980, 2],
      [1050, 2], [1180, 2], [1200, 2], [1280, 2], [1366, 2], [1440, 3], [1656, 3],
    ];
    for (const theme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: theme });
      await expect(appearance(page).root).toHaveAttribute('data-theme', theme);
      for (const [width, columns] of widths) {
        await page.setViewportSize({ width, height: 1000 });
        await expect.poll(() => cards.evaluateAll((elements) => {
          const row = elements[0].getBoundingClientRect().top;
          return elements.filter((element) => element.getBoundingClientRect().top === row).length;
        }), { message: `${theme} at ${width}px` }).toBe(columns);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      }
    }
    const titles = await cards.getByRole('heading').allTextContents();
    assert.deepEqual(titles, items.map(({ title }) => title));
  });

  test('Workspace palettes keep colours readable and layout stable across routes', async ({ page }, testInfo) => {
    await installAgentFixture(page);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const team = {
      id: '11111111-1111-4111-8111-111111111111',
      name: 'Delivery',
      description: 'Ship the next release.',
      foreman_id: AGENT_ID,
      expert_ids: [],
      members: [agentProfile.summary],
      archived: false,
      repository_count: 1,
      feedback: [],
    };
    await page.route('**/api/teams', (route) => route.fulfill({ json: { teams: [team] } }));
    await page.route('**/api/teams/' + team.id, (route) => route.fulfill({ json: team }));
    const routes = [
      ['work', '/work-items', 'Work in motion.'],
      ['create', '/work-items/new', 'New work item'],
      ['detail', '/work-items/work-1', 'Fix worker recovery'],
      ['conversation', '/work-items/work-1/conversations/owner-1', 'Fix worker recovery'],
      ['agents', '/agents', 'Agents.'],
      ['profile', '/agents/' + AGENT_ID, 'Atlas Research'],
      ['teams', '/teams', 'Teams.'],
      ['team', '/teams/' + team.id, 'Delivery.'],
      ['repositories', '/repositories', 'Repositories.'],
    ];
    const palettes = {
      light: {
        canvas: 'rgb(255, 255, 255)',
        navigation: 'rgb(242, 241, 238)',
        card: 'rgb(248, 247, 245)',
        control: 'rgb(129, 126, 132)',
        focus: 'rgb(157, 54, 42)',
        open: 'rgb(35, 87, 125)',
      },
      dark: {
        canvas: 'rgb(11, 11, 13)',
        navigation: 'rgb(37, 38, 41)',
        card: 'rgb(24, 24, 27)',
        control: 'rgb(122, 123, 132)',
        focus: 'rgb(255, 162, 138)',
        open: 'rgb(163, 206, 238)',
      },
    };
    const geometry = () =>
      page.locator('main :is(h1, .directory-card)').evaluateAll((elements) =>
        elements.map((element) => {
          const { x, y, width, height } = element.getBoundingClientRect();
          return [x, y, width, height];
        }),
      );
    for (const [name, path, title] of routes) {
      await page.emulateMedia({ colorScheme: 'light' });
      await page.goto(origin + path);
      await page.getByRole('heading', { name: title, exact: true, level: 1 }).waitFor();
      if (['work', 'agents', 'teams'].includes(name)) {
        await page.locator('.directory-card').first().waitFor();
      }
      await page.evaluate(() => document.fonts.ready);
      const baseline = await geometry();
      for (const [theme, colors] of Object.entries(palettes)) {
        await page.emulateMedia({ colorScheme: theme });
        await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
        await expect(page.locator('html')).toHaveCSS('background-color', colors.canvas);
        await expect(page.locator('.sidebar')).toHaveCSS('background-color', colors.navigation);
        assert.deepEqual(await geometry(), baseline, `${path} ${theme} dimensions and card count`);
        if (name === 'work') {
          await expect(page.locator('.work-card')).toHaveCSS('background-color', colors.card);
          await expect(page.locator('.work-card .status-pill')).toHaveCSS('color', colors.open);
        }
        if (name === 'teams') {
          await page.getByRole('button', { name: 'New team', exact: true }).click();
          const dialog = page.getByRole('dialog');
          const field = dialog.getByRole('textbox', { name: 'Name', exact: true });
          await expect(field).toHaveCSS('border-color', colors.control);
          await page.keyboard.press('Tab');
          await field.focus();
          await expect(field).toHaveCSS('border-color', colors.focus);
          await page.keyboard.press('Escape');
          await expect(dialog).toBeHidden();
        }
        const { violations } = await new AxeBuilder({ page }).withRules(['color-contrast']).analyze();
        assert.deepEqual(
          violations.flatMap((violation) =>
            violation.nodes.map(({ target, failureSummary }) => ({ target, failureSummary })),
          ),
          [],
          `${path} ${theme} contrast`,
        );
        await page.screenshot({
          path: testInfo.outputPath(`${name}-${theme}.png`),
          animations: 'disabled',
        });
      }
    }
    await page.setViewportSize({ width: 390, height: 844 });
    for (const [theme, colors] of Object.entries(palettes)) {
      await page.emulateMedia({ colorScheme: theme });
      await page.goto(origin + '/work-items');
      await expect(page.locator('.work-card')).toBeVisible();
      await expect(page.locator('header.mobile-header')).toHaveCSS(
        'background-color', colors.navigation,
      );
      const trigger = page.getByRole('button', { name: 'Open navigation' });
      await trigger.click();
      const drawer = page.getByRole('dialog', { name: 'Workspace navigation' });
      await expect(drawer).toHaveCSS('background-color', colors.navigation);
      await page.screenshot({
        path: testInfo.outputPath(`phone-navigation-${theme}.png`),
        animations: 'disabled',
      });
      await page.keyboard.press('Escape');
      await expect(trigger).toBeFocused();
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
  });

  test('appearance follows the system and saves explicit choices across entry pages', async ({ page }, testInfo) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await installFixture(page);
    const theme = appearance(page);
    await page.goto(origin + '/work-items');
    await expect(theme.root).toHaveAttribute('data-theme', 'light');
    await expect(theme.system).toHaveAttribute('aria-pressed', 'true');
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(theme.root).toHaveAttribute('data-theme', 'dark');
    await theme.light.focus();
    await expect(theme.light).toHaveCSS('outline-style', 'solid');
    await theme.control.screenshot({ path: testInfo.outputPath('appearance-desktop.png') });
    await page.keyboard.press('Enter');
    await expect(theme.root).toHaveAttribute('data-theme', 'light');
    await expect(theme.dark).toBeFocused();
    assert.equal(new URL(page.url()).pathname, '/work-items');

    await page.goto(origin + '/sign-in?error=failed');
    await expect(theme.root).toHaveAttribute('data-theme', 'light');
    await expect(theme.root).toHaveCSS('color-scheme', 'light');
    await expect(theme.root).toHaveCSS('background-color', 'rgb(255, 255, 255)');
    await expect(page.getByRole('link', { name: 'Sign in with GitHub' })).toBeVisible();
    await expect(page.getByRole('alert')).toBeVisible();
    await page.goto(origin + '/work-items');
    await expect(theme.root).toHaveAttribute('data-theme', 'light');
    await theme.system.click();
    await expect(theme.root).toHaveAttribute('data-theme', 'dark');
    await page.emulateMedia({ colorScheme: 'light' });
    await expect(theme.root).toHaveAttribute('data-theme', 'light');
  });

  test('appearance applies in the phone drawer when browser storage is blocked', async ({ page }, testInfo) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await page.addInitScript(() => {
      Object.defineProperty(window, 'localStorage', {
        get() { throw new DOMException('Storage is blocked', 'SecurityError'); },
      });
    });
    await page.setViewportSize({ width: 320, height: 568 });
    await installFixture(page);
    await page.goto(origin + '/work-items');
    const theme = appearance(page);
    await expect(theme.control).toBeHidden();
    await page.getByRole('button', { name: 'Open navigation' }).click();
    await expect(theme.control).toBeVisible();
    await theme.dark.click();
    await expect(theme.root).toHaveAttribute('data-theme', 'dark');
    await expect(theme.system).toHaveAttribute('aria-pressed', 'false');
    await theme.control.screenshot({ path: testInfo.outputPath('appearance-phone.png') });
    await page.reload();
    await expect(theme.root).toHaveAttribute('data-theme', 'light');
  });

  test('appearance resolves on both entry pages before the first rendered frame', async ({ page }) => {
    await page.route('**/assets/*.js', (route) => route.abort());
    await page.addInitScript(() => {
      localStorage.setItem('briquettes.appearance', 'invalid');
      const atBody = new MutationObserver(() => {
        if (!document.body) return;
        atBody.disconnect();
        requestAnimationFrame(() => {
          window.firstTheme = getComputedStyle(document.documentElement).colorScheme;
        });
      });
      atBody.observe(document, { subtree: true, childList: true });
    });
    for (const theme of ['dark', 'light']) {
      await page.emulateMedia({ colorScheme: theme });
      for (const path of ['/work-items', '/sign-in']) {
        await page.goto(origin + path);
        await page.waitForFunction((expected) => window.firstTheme === expected, theme);
        await expect(appearance(page).root).toHaveAttribute('data-theme', theme);
      }
    }
  });

  test('illustrated sign-in keeps its GitHub action and error feedback in both themes', async ({ page }, testInfo) => {
    for (const theme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [1440, 320]) {
        await page.setViewportSize({ width, height: width === 320 ? 568 : 1000 });
        await page.goto(origin + '/sign-in?returnTo=%2Fwork-items%2Fwork-1');
        await expect(page.getByRole('img', { name: 'Two pressed charcoal briquettes with a small ember' })).toBeVisible();
        await expect(page.getByRole('alert')).toHaveCount(0);
        const github = page.getByRole('link', { name: 'Sign in with GitHub', exact: true });
        const destination = '/api/auth/github/login?returnTo=%2Fwork-items%2Fwork-1';
        await expect(github).toHaveAttribute('href', destination);
        await page.keyboard.press('Tab');
        await expect(github).toBeFocused();
        await expect(github).toHaveCSS('outline-style', 'solid');

        await page.goto(origin + '/sign-in?error=failed&returnTo=%2Fwork-items%2Fwork-1');
        await expect(page.getByRole('alert')).toHaveText('GitHub sign-in could not be completed. Try again.');
        await expect(github).toHaveAttribute('href', destination);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
        const { violations } = await new AxeBuilder({ page }).analyze();
        assert.deepEqual(violations.map(({ id, nodes }) => ({ id, targets: nodes.map(({ target }) => target) })), []);
        await page.screenshot({ path: testInfo.outputPath(`sign-in-${theme}-${width}.png`) });
      }
    }
  });

  test('browser metadata follows appearance and keeps the installed app identity', async ({ page }) => {
    await installFixture(page);
    const response = await page.request.get(origin + '/manifest.json');
    const manifest = await response.json();
    assert.deepEqual([manifest.id, manifest.start_url, manifest.scope, manifest.display], ['/', '/', '/', 'standalone']);
    assert.equal(manifest.theme_color, '#202124');
    assert.equal(manifest.background_color, '#202124');
    for (const path of ['/work-items', '/sign-in']) {
      await page.emulateMedia({ colorScheme: 'light' });
      await page.goto(origin + path);
      await expect(page.locator('link[rel="manifest"]')).toHaveAttribute('href', '/manifest.json');
      await expect(page.locator('link[rel="icon"]')).toHaveAttribute('href', '/favicon.svg');
      for (const size of [167, 180]) {
        await expect(page.locator(`link[rel="apple-touch-icon"][sizes="${size}x${size}"]`))
          .toHaveAttribute('href', `/icons/apple-${size}.png`);
      }
      await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute('content', '#ffffff');
      await page.emulateMedia({ colorScheme: 'dark' });
      await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute('content', '#0b0b0d');
    }
  });

  test('desktop and phone show the Briquettes mark', async ({ page }, testInfo) => {
    const design = new URL('../../.skillsaw/briquettes.svg', import.meta.url);
    const designURL = `data:image/svg+xml;base64,${await readFile(design, 'base64')}`;
    await installFixture(page);
    for (const [name, width, height] of [
      ['desktop', 1440, 1000],
      ['phone', 390, 844],
    ]) {
      await page.setViewportSize({ width, height });
      await page.goto(origin + '/work-items');
      const { link, compareMark } = workspaceBrand(page);
      await link.waitFor();
      assert.match(await link.innerText(), /Briquettes/);
      assert.equal(await link.getAttribute('href'), '/work-items');
      const ratio = await compareMark(designURL);
      await testInfo.attach(`design-match: Briquettes mark on ${name}`, {
        body: JSON.stringify({ ref: '.skillsaw/briquettes.svg', ratio, pass: ratio === 0, threshold: 0 }),
        contentType: 'application/json',
      });
      assert.equal(ratio, 0, 'the Workspace mark matches the approved design');
      await page.evaluate(() => document.fonts.ready);
      await link.screenshot({ path: testInfo.outputPath(`brand-${name}.png`) });
    }
  });
  test('Go-served release routes assets and cache policies', async ({ page }) => {
    for (const path of [
      '/',
      '/work-items/new',
      '/work-items/work-1/conversations/owner-1',
      '/work-items',
      '/work-items/work-1',
    ]) {
      const response = await page.request.get(origin + path);
      assert.equal(response.status(), 200, path);
      assert.equal(response.headers()['cache-control'], 'no-cache');
    }
    for (const path of [
      '/assets/missing.js',
      '/assets/sign-in-moonlit-ridge-1b25796d.jpg',
      '/icons/missing.png',
      '/manifest-missing.json',
      '/api/missing',
    ]) {
      assert.equal((await page.request.get(origin + path)).status(), 404, path);
    }
    const files = (
      await readdir(ROOT + 'web/dist/assets', { recursive: true, withFileTypes: true })
    )
      .filter((entry) => entry.isFile())
      .map((entry) => relative(ROOT + 'web/dist/assets', join(entry.parentPath, entry.name)));
    for (const file of files) {
      const response = await page.request.get(origin + '/assets/' + file);
      assert.equal(response.status(), 200, file);
      assert.equal(response.headers()['cache-control'], 'public, max-age=31536000, immutable');
      if (file.endsWith('.js')) {
        const script = await response.text();
        for (const marker of [
          'Vitest failed',
          'same-mounted recovery protects a newer draft',
          'Question answers | Ember + Harnessed',
          'Transcript | Joinery MessageScroller',
          'Controlled workspace dialogs | Joinery harness',
          'List search | Joinery InputHarness',
        ]) {
          assert(!script.includes(marker), 'test runtime must not ship: ' + marker);
        }
      }
    }
    for (const path of [
      '/appearance.js',
      '/favicon.svg',
      '/manifest.json',
      '/icons/apple-180.png',
      '/icons/apple-167.png',
    ]) {
      const response = await page.request.get(origin + path);
      assert.equal(response.status(), 200, path);
      assert.equal(response.headers()['cache-control'], 'no-cache');
    }
    const html = await readFile(ROOT + 'web/dist/index.html', 'utf8');
    assert(!html.includes('/@embroider/'), 'virtual assets must be rewritten');
  });
  test('direct load root redirect reload and browser history', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/');
    await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
    assert.equal(new URL(page.url()).pathname, '/work-items');
    await page.getByRole('navigation', { name: 'Recent work items' }).getByRole('link', { name: 'Fix worker recovery' }).click();
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    await page.goBack();
    await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
    await page.reload();
    await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
  });
  test('work item links back to the work item list', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items/work-1');
    const title = page.getByRole('heading', { name: 'Fix worker recovery', exact: true });
    await title.waitFor();
    const back = page.getByRole('link', { name: 'All work items', exact: true });
    await back.waitFor();
    const [backBox, titleBox] = await Promise.all([back.boundingBox(), title.boundingBox()]);
    assert(backBox.y + backBox.height <= titleBox.y, 'the back link appears above the title');
    await back.click();
    await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
    assert.equal(new URL(page.url()).pathname, '/work-items');
  });
  test('leaving a deep-linked turn keeps the conversation and clears its focused read', async ({ page }) => {
    const history = detail('owner-1');
    const archived = {
      ...history.tasks[0],
      id: 'archived-turn',
      entries: [{ id: 'archived-text', role: 'agent', kind: 'message', text: 'Archived reply' }],
    };
    await installFixture(page, {
      conversation: { ...history, tasks: [...history.tasks, archived] },
      conversationPage: () => history,
    });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1/turns/archived-turn');
    const focused = page.locator('#task-archived-turn:focus');
    await focused.waitFor();
    const composer = page.getByRole('textbox', { name: 'Message the foreman' });
    await composer.fill('Draft for this conversation');
    const mountedComposer = await composer.elementHandle();

    await page
      .getByRole('complementary', { name: 'Team and work' })
      .getByRole('link', { name: /Foreman/ })
      .click();
    await page.locator('#task-archived-turn').waitFor({ state: 'detached' });
    assert.equal(new URL(page.url()).pathname, '/work-items/work-1/conversations/owner-1');
    assert(await composer.evaluate((node, previous) => node === previous, mountedComposer));

    await page.goBack();
    await focused.waitFor();
    assert.equal(await composer.inputValue(), 'Draft for this conversation');
    await mountedComposer.dispose();
  });
  test('scoped lane links and read-only expert transcript', async ({ page }) => {
    const fixture = await installFixture(page);
    await page.goto(origin + '/work-items/work-1');
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    await page.locator('.swim-lane').filter({ has: page.getByRole('heading', { name: 'Spec', exact: true }) }).locator('.request-card').click();
    await page.getByText('Read-only expert conversation').waitFor();
    assert.equal(await page.getByRole('textbox', { name: 'Message the foreman' }).count(), 0);
    assert.equal(new URL(page.url()).search, '');
    await page.locator('#task-expert-1-task:focus').waitFor();
    assert.equal(
      new URL(page.url()).pathname,
      '/work-items/work-1/conversations/expert-1/turns/expert-1-task',
    );
    assert(fixture.calls.some((call) => call.path.includes('/tasks/expert-1-task/view')));

    const activeConversation = page.locator('.sidebar .recent-nav a.active');
    await activeConversation.getByText('Fix worker recovery', { exact: true }).waitFor();
    const team = page.getByRole('complementary', { name: 'Team and work' });
    await team.getByText('Pending', { exact: true }).waitFor();
    assert.equal(await team.getByText('Platform', { exact: true }).count(), 0);
    await team.getByRole('link', { name: /Implement/ }).click();
    await page.getByRole('heading', { name: 'Implement conversation' }).waitFor();
    assert.equal(new URL(page.url()).pathname, '/work-items/work-1/conversations/implement-1');
    assert.equal((await activeConversation.textContent()).trim(), 'Fix worker recovery');
    await page.goBack();
    await page.locator('#task-expert-1-task:focus').waitFor();
    await page.goForward();
    await page.getByRole('heading', { name: 'Implement conversation' }).waitFor();
    const header = page.locator('.workspace-header');
    const mountedHeader = await header.elementHandle();
    await team.getByRole('link', { name: /Spec/ }).click();
    await page.getByRole('heading', { name: 'Spec conversation' }).waitFor();
    assert(await header.evaluate((node, previous) => node === previous, mountedHeader));
    assert.equal(new URL(page.url()).search, '');
    await mountedHeader.dispose();

    await page.getByRole('link', { name: 'Return to foreman' }).click();
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    await page.getByRole('textbox', { name: 'Message the foreman' }).waitFor();
  });
  test('switching to a tool-heavy conversation stays on its latest turns', async ({ page }) => {
    const incoming = { ...detail('expert-1'), name: 'Tool results' };
    incoming.tasks = Array.from({ length: 64 }, (_, turn) => ({
      id: 'tool-turn-' + turn,
      context_id: incoming.id,
      status: 'completed',
      entries: Array.from({ length: (turn % 9) + 3 }, (_, tool) => ({
        id: 'tool-' + turn + '-' + tool,
        role: 'agent',
        kind: 'tool',
        tool_name: 'inspect_artifact',
        text: JSON.stringify({ response: { result: 'Checked the build output' } }),
      })),
    }));
    await installFixture(page, { conversation: incoming });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    const distances = await page
      .getByRole('complementary', { name: 'Team and work' })
      .getByRole('link', { name: /Spec/ })
      .evaluate(async (link) => {
        link.click();
        const distances = [];
        for (let frame = 0; frame < 60 && distances.length < 8; frame++) {
          await new Promise((resolve) => requestAnimationFrame(resolve));
          const viewport = document.getElementById('task-tool-turn-63')?.closest('.transcript');
          if (viewport) {
            distances.push(viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop);
          }
        }
        return distances;
      });
    assert.equal(distances.length, 8, 'sampled the first frames of the new conversation');
    assert(
      distances.every((distance) => distance < 80),
      `distance from latest turn: ${distances}`,
    );
  });
  test('tools raw output grouped byline and safe GFM', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const transcript = page.getByRole('region', { name: 'Conversation transcript' });
    await transcript.getByRole('table').waitFor();
    assert.equal(await transcript.getByRole('article', { name: 'Foreman message' }).count(), 1);
    await page.getByRole('button', { name: 'Expand all tools' }).click();
    await transcript.getByRole('heading', { name: 'Arguments', exact: true }).waitFor();
    await transcript
      .getByText('Recovery keeps the original message identity.', { exact: true })
      .waitFor();
    await transcript.getByText('Raw payload', { exact: true }).click();
    await transcript.getByLabel('Raw tool payload').waitFor();
    await page.getByRole('button', { name: 'Collapse all tools' }).click();
    assert.equal(
      await transcript.getByRole('heading', { name: 'Arguments', exact: true }).count(),
      0,
    );
    await page.reload();
    await page.getByRole('table').waitFor();
    assert.equal(
      await transcript.getByRole('heading', { name: 'Arguments', exact: true }).count(),
      0,
    );
  });
  test('composer focus drafts navigation reload Enter Shift Enter and IME', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.waitFor();
    assert(await input.evaluate((el) => el === document.activeElement));
    await input.fill('A newer draft');
    await input.press('Shift+Enter');
    assert((await input.inputValue()).includes('\n'));
    await input.dispatchEvent('keydown', { key: 'Enter', isComposing: true });
    assert((await input.inputValue()).includes('A newer draft'));
    await page
      .getByRole('link', { name: /^Work items\b/ })
      .first()
      .click();
    await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
    await page
      .getByRole('navigation', { name: 'Recent work items' })
      .getByRole('link', { name: 'Fix worker recovery' })
      .click();
    await page.getByRole('link', { name: 'Talk to foreman' }).click();
    await input.waitFor();
    assert((await input.inputValue()).startsWith('A newer draft'));
    await page.reload();
    await input.waitFor();
    assert((await input.inputValue()).startsWith('A newer draft'));
  });
  test('search filters counts and recorded pre-conversation request', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items');
    await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
    await page.getByRole('radio', { name: 'Completed 0' }).click();
    await page.getByText('No work items here', { exact: true }).waitFor();
    await page.getByRole('radio', { name: 'Open 1' }).click();
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    await page.locator('.mini-team [title="Review (Pending)"]').waitFor();
    await page.locator('.mini-team').getByText('1 pending', { exact: true }).waitFor();
    await page.getByRole('textbox', { name: 'Search work items' }).fill('missing');
    await page.getByText('No matching work', { exact: true }).waitFor();
    await page.getByRole('textbox', { name: 'Search work items' }).fill('');
    await page.getByRole('main').getByRole('link', { name: /Fix worker recovery/ }).click();
    await page.getByText('review-request-1', { exact: true }).waitFor();
    await page.getByText('No conversation recorded yet', { exact: true }).waitFor();
  });
  test('Teams filters show totals while searching', async ({ page }) => {
    await installFixture(page);
    const teams = [
      { id: 'team-1', name: 'Delivery', archived: false },
      { id: 'team-2', name: 'Platform', archived: false },
      { id: 'team-3', name: 'Archive', archived: true },
    ].map((team) => ({ ...team, description: '', feedback: [], members: [], repository_count: 0 }));
    await page.route('**/api/teams', (route) => route.fulfill({ json: { teams } }));
    await page.goto(origin + '/teams');
    await page.getByRole('link', { name: 'Delivery', exact: true }).waitFor();
    const active = page.getByRole('radio', { name: 'Active 2', exact: true });
    const archived = page.getByRole('radio', { name: 'Archived 1', exact: true });
    const search = page.getByRole('textbox', { name: 'Search teams' });
    await search.fill('missing');
    await page.getByRole('heading', { name: 'No teams found' }).waitFor();
    await active.waitFor();
    await archived.waitFor();
    await search.fill('');
    await archived.click();
    await page.getByRole('link', { name: 'Archive', exact: true }).waitFor();
  });
  test('directory search shows a single focus ring', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items');
    const search = page.getByRole('textbox', { name: 'Search work items' });
    await search.focus();
    const { inputOutline, groupShadow } = await search.evaluate((input) => ({
      inputOutline: getComputedStyle(input).outlineStyle,
      groupShadow: getComputedStyle(input.closest('[data-slot="input-group"]')).boxShadow,
    }));
    assert.equal(inputOutline, 'none', 'the input has no separate outline');
    assert.notEqual(groupShadow, 'none', 'the input group has a focus ring');

    await page.emulateMedia({ forcedColors: 'active' });
    const groupOutline = await search.evaluate(
      (input) => getComputedStyle(input.closest('[data-slot="input-group"]')).outlineStyle,
    );
    assert.equal(groupOutline, 'solid', 'the input group keeps an outline in forced colors');
  });
  test('status selector dismisses and records cancellation without moving', async ({ page }) => {
    const fixture = await installFixture(page);
    await page.goto(origin + '/work-items/work-1');
    const status = workItemStatus(page);
    await status.open.waitFor();
    const originBox = await status.box();
    const foremanBox = await page.getByRole('link', { name: 'Talk to foreman' }).boundingBox();
    assert.equal(originBox.height, foremanBox.height);
    assert(originBox.x > foremanBox.x + foremanBox.width, 'status is to the right of the Foreman link');
    const dialog = await status.select('Canceled');
    await dialog.waitFor();
    assert.match(await dialog.textContent(), /best effort/);
    await page.keyboard.press('Escape');
    await dialog.waitFor({ state: 'hidden' });
    await status.open.and(page.locator(':focus')).waitFor();
    assert.equal(fixture.calls.filter((call) => call.method === 'POST').length, 0);
    await status.select('Canceled');
    await dialog.getByRole('textbox', { name: 'Cancellation message (optional)' }).fill('Plans changed.');
    await dialog.getByRole('button', { name: 'Cancel work item', exact: true }).click();
    await page.getByRole('heading', { name: 'Cancellation message' }).waitFor();
    await page.getByText('Plans changed.', { exact: true }).waitFor();
    assert.deepEqual(await status.box(), originBox);
    assert.equal(await status.open.count(), 0);
    assert.deepEqual(JSON.parse(fixture.calls.find((call) => call.path.endsWith('/cancel')).body), { summary: 'Plans changed.' });
    await page.reload();
    await status.result('Canceled').waitFor();
  });
  test('status selector records completion and displays the saved summary', async ({ page }) => {
    const fixture = await installFixture(page);
    await page.goto(origin + '/work-items/work-1');
    const status = workItemStatus(page);
    await status.open.waitFor();
    const originBox = await status.box();
    const dialog = await status.select('Completed');
    assert.match(await dialog.textContent(), /Agents can still have active work/);
    assert.match(await dialog.textContent(), /schedule sandbox deletion/);
    await dialog.getByRole('textbox', { name: 'Completion summary (optional)' }).fill('Verified **the fix**.');
    await dialog.getByRole('button', { name: 'Complete work item', exact: true }).click();
    await status.result('Completed').waitFor();
    await page.getByRole('heading', { name: 'Completion summary' }).waitFor();
    await page.getByText('the fix', { exact: true }).waitFor();
    assert.deepEqual(await status.box(), originBox);
    const complete = fixture.calls.findIndex((call) => call.path.endsWith('/complete'));
    assert(complete >= 0);
    assert.deepEqual(JSON.parse(fixture.calls[complete].body), { summary: 'Verified **the fix**.' });
    assert(fixture.calls.slice(complete + 1).some((call) => call.path === '/api/work-items/work-1'));
    assert(fixture.calls.slice(complete + 1).some((call) => call.path === '/api/work-items'));
  });
  test('status selector reads the saved outcome after a closure conflict', async ({ page }) => {
    const fixture = await installFixture(page, { completeStatus: 409 });
    await page.goto(origin + '/work-items/work-1');
    const status = workItemStatus(page);
    const dialog = await status.select('Completed');
    fixture.item.status = 'canceled';
    fixture.item.summary = 'The request was withdrawn.';
    await dialog.getByRole('button', { name: 'Complete work item', exact: true }).click();
    await status.result('Canceled').waitFor();
    await page.getByText(fixture.item.summary, { exact: true }).waitFor();
    await page.getByRole('status').filter({ hasText: 'Briquettes did not accept the request' }).waitFor();
    const write = fixture.calls.findIndex((call) => call.path.endsWith('/complete'));
    assert(write >= 0);
    assert(fixture.calls.slice(write + 1).some((call) => call.path === '/api/work-items/work-1'));
    assert(fixture.calls.slice(write + 1).some((call) => call.path === '/api/work-items'));
  });
  test('status selector reloads after a stale Workspace session', async ({ page }) => {
    const fixture = await installFixture(page);
    await page.route('**/api/work-items/work-1/complete', (route) => route.fulfill({
      status: 409,
      headers: { 'X-Briquettes-Session-Changed': 'true' },
      json: { code: 'session_changed', message: 'Reload the workspace.' },
    }), { times: 1 });
    await page.goto(origin + '/work-items/work-1');
    const status = workItemStatus(page);
    const dialog = await status.select('Completed');
    await Promise.all([
      page.waitForEvent('framenavigated', { predicate: (frame) => frame === page.mainFrame() }),
      dialog.getByRole('button', { name: 'Complete work item', exact: true }).click(),
    ]);
    await status.open.waitFor();
    assert.equal(fixture.item.status, 'open');
    assert(!fixture.calls.some((call) => call.method === 'POST'));
  });
  test('status selector reflects Foreman completion on query refresh', async ({ page }) => {
    const fixture = await installFixture(page);
    await page.goto(origin + '/work-items/work-1');
    const status = workItemStatus(page);
    await status.open.waitFor();
    const originBox = await status.box();
    fixture.item.status = 'completed';
    fixture.item.summary = 'The Foreman verified the result.';
    await status.result('Completed').waitFor({ timeout: 15000 });
    await page.getByText(fixture.item.summary, { exact: true }).waitFor();
    assert.deepEqual(await status.box(), originBox);
    assert(!fixture.calls.some((call) => call.method === 'POST'));
  });
  test('mobile drawer team dismissal focus and overflow', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await installFixture(page);
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    const trigger = page.getByRole('button', { name: 'Open navigation' });
    await trigger.click();
    await page.getByRole('dialog').waitFor();
    await page.keyboard.press('Escape');
    await page.getByRole('dialog').waitFor({ state: 'hidden' });
    await trigger.and(page.locator(':focus')).waitFor();
    await page.getByRole('button', { name: 'Show team' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.waitFor();
    await dialog.getByText('Pending', { exact: true }).waitFor();
    await dialog.getByRole('link', { name: /Spec/ }).click();
    await page.getByText('Read-only expert conversation').waitFor();
    assert.equal(await page.getByRole('dialog').count(), 0);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
  });
  test('workspace account signs out from the desktop sidebar and mobile drawer', async ({ page }) => {
    await installFixture(page);
    const login = 'dev-user';
    const sessionDetails = {
      id: '42',
      name: login,
      expires_at: new Date(Date.now() + 30 * 60 * 1000).toISOString(),
    };
    const shell = await readFile(ROOT + 'web/dist/index.html', 'utf8');
    const serveShell = (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: shell.replace(
          '</head>',
          '<meta name="briquettes-user-id" content="42">' +
            '<meta name="briquettes-user-login" content="dev-user"></head>',
        ),
      });
    await page.route(origin + '/work-items', serveShell);
    let signOutAttempts = 0;
    await page.route('**/api/auth/session', (route) => {
      if (route.request().method() === 'GET') return route.fulfill({ json: sessionDetails });
      assert.equal(route.request().method(), 'POST');
      assert.equal(route.request().headers()['x-briquettes-user-id'], '42');
      signOutAttempts++;
      return route.fulfill({ status: signOutAttempts === 1 ? 500 : 204 });
    });
    await page.goto(origin + '/work-items');
    const account = page.getByRole('button', { name: 'Account', exact: true });
    const signOut = page.getByRole('button', { name: 'Sign out', exact: true });
    await account.click();
    await page.getByText('@' + login, { exact: true }).waitFor();
    await signOut.and(page.locator(':focus')).waitFor();
    await page.keyboard.press('Escape');
    await signOut.waitFor({ state: 'hidden' });
    await account.and(page.locator(':focus')).waitFor();
    await account.click();
    await signOut.click();
    await page.getByRole('alert').getByText('Briquettes could not sign you out. Try again.').waitFor();

    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: 320, height: 568 });
    await account.waitFor({ state: 'hidden' });
    await page.getByRole('button', { name: 'Open navigation' }).click();
    const drawer = page.getByRole('dialog', { name: 'Workspace navigation' });
    await drawer.getByText('@' + login, { exact: true }).waitFor();
    const mobileSignOut = drawer.getByRole('button', { name: 'Sign out', exact: true });
    await mobileSignOut.waitFor();
    const bounds = await mobileSignOut.boundingBox();
    assert(bounds && bounds.y + bounds.height <= 568, 'sign out fits in the open drawer');
    const otherTab = await page.context().newPage();
    await installFixture(otherTab);
    await otherTab.route(origin + '/work-items', serveShell);
    await otherTab.route('**/api/auth/session', (route) => route.fulfill({ json: sessionDetails }));
    await Promise.all([
      otherTab.waitForResponse('**/api/auth/session'),
      otherTab.goto(origin + '/work-items'),
    ]);
    await mobileSignOut.click();
    await page.waitForURL(origin + '/sign-in');
    await otherTab.waitForURL(origin + '/sign-in?returnTo=%2Fwork-items');
    assert.equal(signOutAttempts, 2);
  });
  test('Foreman title updates after the owning work item finishes loading', async ({ page }) => {
    await installFixture(page);
    let releaseItem;
    const itemGate = new Promise((resolve) => { releaseItem = resolve; });
    await page.route('**/api/work-items/work-1', async (route) => {
      await itemGate;
      await route.fallback();
    });
    try {
      await page.goto(origin + '/work-items/work-1/conversations/owner-1');
      await page.getByRole('heading', { name: 'Foreman conversation', exact: true }).waitFor();
    } finally {
      releaseItem();
    }
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
  });
  test('Foreman title has a fallback when the owning work item is unavailable', async ({ page }) => {
    await installFixture(page);
    await page.route('**/api/work-items/work-1', (route) =>
      route.fulfill({ status: 503, json: { message: 'Work item unavailable' } }),
    );
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByRole('heading', { name: 'Foreman conversation', exact: true }).waitFor();
    await page.getByRole('region', { name: 'Conversation transcript' }).waitFor();
  });
  for (const status of ['open', 'failed']) {
    test(`Foreman startup shows ${status} without leaving work item detail`, async ({ page }) => {
      const fixture = await installFixture(page);
      await page.goto(origin + '/work-items/new');
      await page.getByRole('textbox', { name: 'Title', exact: true }).fill('First work item');
      await page.getByRole('textbox', { name: 'Description', exact: true }).fill('First request');
      await page.getByRole('button', { name: 'Create work item', exact: true }).click();
      await page.waitForURL('**/work-items/created-work-1');
      const panel = page.getByRole('region', { name: 'Agent swim lanes' });
      const link = page.getByRole('link', { name: 'Talk to foreman' });
      await panel.getByRole('heading', { name: 'Foreman', exact: true }).waitFor();
      await panel.getByText('Starting conversation…', { exact: true }).waitFor();
      assert.equal(await link.count(), 0);

      fixture.createdItem.foreman.session_id = 'created-1';
      await page.waitForResponse((response) => response.url().endsWith('/api/work-items/created-work-1'), {
        timeout: 12000,
      });
      assert.equal(await link.count(), 0, 'a bound context does not enable the pending link');
      fixture.finishStartup(status);
      if (status === 'open') {
        await link.waitFor({ timeout: 12000 });
        assert.equal(new URL(page.url()).pathname, '/work-items/created-work-1');
        await link.click();
        await page.waitForURL('**/work-items/created-work-1/conversations/created-1');
        await page.getByRole('region', { name: 'Conversation transcript' })
          .getByText('First request', { exact: true }).waitFor();
      } else {
        await panel.getByText('The Foreman conversation could not start.', { exact: true })
          .waitFor({ timeout: 12000 });
        assert.equal(await link.count(), 0);
      }
      assert.equal(fixture.calls.filter(
        (call) => call.path === '/api/a2a' && JSON.parse(call.body).method === 'SendMessage',
      ).length, 0);
    });
  }
  test('definite rejection retry preserves message identity with blocked storage', async ({ page }) => {
    await page.addInitScript(() => {
      Storage.prototype.setItem = () => {
        throw new DOMException('blocked', 'SecurityError');
      };
    });
    const fixture = await installFixture(page, { sendStatus: 409 });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.fill('Retry without duplicate');
    await input.press('Enter');
    await page.getByRole('button', { name: 'Retry send', exact: true }).waitFor();
    await page.getByRole('button', { name: 'Edit message', exact: true }).waitFor();
    fixture.sendStatus = 200;
    await page.getByRole('button', { name: 'Retry send', exact: true }).click();
    await page
      .getByRole('button', { name: 'Retry send', exact: true })
      .waitFor({ state: 'hidden' });
    const sends = fixture.calls
      .filter((c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage')
      .map((c) => JSON.parse(c.body).params.message);
    assert.equal(sends.length, 2);
    assert.equal(sends[0].messageId, sends[1].messageId);
    assert.equal(await page.getByText('Retry without duplicate', { exact: true }).count(), 1);
  });
  test('uncertain delivery read-only recovery survives reload', async ({ page }) => {
    const fixture = await installFixture(page, { sendStatus: 503 });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.fill('Possibly accepted');
    await input.press('Enter');
    await page.getByRole('button', { name: 'Check again', exact: true }).waitFor();
    assert.equal(await page.getByRole('button', { name: 'Retry send', exact: true }).count(), 0);
    await page.reload();
    await page.getByRole('button', { name: 'Check again', exact: true }).click();
    const sends = fixture.calls.filter(
      (c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage',
    );
    assert.equal(sends.length, 1);
    assert.equal(await page.getByText('Possibly accepted', { exact: true }).count(), 1);
  });
  test('accepted history omitting text retains optimistic content', async ({ page }) => {
    await installFixture(page, { omitAcceptedText: true });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.fill('Keep omitted text');
    await input.press('Enter');
    await page.getByText('Keep omitted text', { exact: true }).waitFor();
    await page.waitForFunction(() => !document.querySelector('.status-sending'));
    assert.equal(await page.getByText('Keep omitted text', { exact: true }).count(), 1);
    await page.reload();
    await page.getByText('Keep omitted text', { exact: true }).waitFor();
  });
  test('safe markdown links raw HTML fenced code and clipboard', async ({ page }) => {
    const conversation = detail('owner-1');
    conversation.tasks[0].entries = [
      {
        id: 'safe',
        role: 'agent',
        kind: 'message',
        text: '[Docs](https://example.com) [Bad](javascript:alert(1))\n\n<img src=x onerror=alert(1)>\n\n```go\nfmt.Println("safe")\n```',
      },
    ];
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
    await installFixture(page, { conversation });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const link = page.getByRole('link', { name: 'Docs', exact: true });
    await link.waitFor();
    assert.equal(await link.getAttribute('target'), '_blank');
    assert.equal(await link.getAttribute('rel'), 'noopener noreferrer');
    assert.equal(await page.getByRole('link', { name: 'Bad', exact: true }).count(), 0);
    assert.equal(await page.locator('.markdown img').count(), 0);
    await page.locator('pre code').waitFor();
    await page.getByRole('button', { name: 'Copy message', exact: true }).click();
    await page.getByRole('button', { name: 'Copied', exact: true }).waitFor();
    assert((await page.evaluate(() => navigator.clipboard.readText())).includes('fmt.Println'));
  });
  test('correlated question answers continue original task after rejection', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    const conversation = detail('owner-1');
    conversation.tasks[0].status = 'input_required';
    conversation.tasks[0].question = {
      id: 'question-1',
      questions: [
        { text: 'Which path?', choices: ['Retry', 'Stop'], multiple: false },
        { text: 'Checks?', choices: ['History', 'Identity'], multiple: true },
      ],
    };
    const fixture = await installFixture(page, { conversation, sendStatus: 409 });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByRole('radio', { name: 'Retry', exact: true }).check();
    await page.getByRole('checkbox', { name: 'History', exact: true }).check();
    await page.getByRole('checkbox', { name: 'Identity', exact: true }).check();
    await appearance(page).dark.click();
    await expect(appearance(page).root).toHaveAttribute('data-theme', 'dark');
    for (const [role, name] of [
      ['radio', 'Retry'], ['checkbox', 'History'], ['checkbox', 'Identity'],
    ]) {
      await expect(page.getByRole(role, { name, exact: true })).toBeChecked();
    }
    await page.getByRole('button', { name: 'Send answers', exact: true }).click();
    await page.getByRole('alert').waitFor();
    fixture.sendStatus = 200;
    await page.getByRole('button', { name: 'Send answers', exact: true }).click();
    await page
      .getByRole('button', { name: 'Send answers', exact: true })
      .waitFor({ state: 'hidden' });
    const sends = fixture.calls
      .filter((c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage')
      .map((c) => JSON.parse(c.body).params.message);
    assert.equal(sends.length, 2);
    for (const message of sends) {
      assert.equal(message.taskId, 'message-1');
      assert.deepEqual(message.metadata['https://kagent.dev/extensions/hitl/v1'], {
        type: 'ask_user_response',
        id: 'question-1',
        answers: [{ answer: ['Retry'] }, { answer: ['History', 'Identity'] }],
      });
    }
  });
  test('stream identity rejection canonical recovery and route cleanup', async ({ page }) => {
    const conversation = detail('owner-1');
    conversation.tasks[0].status = 'working';
    const fixture = await installFixture(page, {
      conversation,
      onSubscribe(control) {
        const canonical = control.conversations.get('owner-1');
        canonical.tasks[0].status = 'completed';
        canonical.tasks[0].entries.push({
          id: 'recovered',
          role: 'agent',
          kind: 'artifact',
          text: 'Recovered canonical artifact',
        });
        return {
          task: {
            id: 'wrong-task',
            contextId: 'wrong-context',
            status: { state: 'TASK_STATE_WORKING' },
            artifacts: [{ artifactId: 'bad', parts: [{ text: 'WRONG IDENTITY' }] }],
          },
        };
      },
    });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByText('Recovered canonical artifact', { exact: true }).waitFor();
    assert.equal(await page.getByText('WRONG IDENTITY', { exact: true }).count(), 0);
    assert.equal(await page.getByText('Recovered canonical artifact', { exact: true }).count(), 1);
    await page
      .getByRole('link', { name: /^Work items\b/ })
      .first()
      .click();
    const before = fixture.calls.filter((c) => c.path === '/api/a2a').length;
    await new Promise((resolve) => setTimeout(resolve, 2500));
    assert.equal(fixture.calls.filter((c) => c.path === '/api/a2a').length, before);
  });
  test('a focused turn shows streamed completion through stale workspace reads', async ({ page }) => {
    const conversation = detail('owner-1');
    conversation.tasks[0].status = 'working';
    let finish;
    const ready = new Promise((resolve) => {
      finish = resolve;
    });
    await installFixture(page, {
      conversation,
      async onSubscribe() {
        await ready;
        return [
          {
            task: {
              id: 'message-1',
              contextId: 'owner-1',
              status: { state: 'TASK_STATE_WORKING' },
              artifacts: [{ artifactId: 'answer', parts: [{ text: 'The final answer' }] }],
            },
          },
          {
            statusUpdate: {
              taskId: 'message-1',
              contextId: 'owner-1',
              status: { state: 'TASK_STATE_COMPLETED' },
            },
          },
        ];
      },
    });
    const isTurnRead = (response) =>
      new URL(response.url()).pathname ===
      '/api/work-items/work-1/conversations/owner-1/tasks/message-1/view';
    const initial = page.waitForResponse(isTurnRead);
    await page.goto(origin + '/work-items/work-1/conversations/owner-1/turns/message-1');
    assert.equal((await (await initial).json()).status, 'working');
    const turn = page.locator('#task-message-1');
    await turn.getByText('Working', { exact: true }).waitFor();

    // Both workspace reads deliberately lag behind the terminal event.
    const refresh = page.waitForResponse(isTurnRead, { timeout: 3000 });
    void refresh.catch(() => {});
    finish();
    await turn.getByText('Completed', { exact: true }).waitFor({ timeout: 3000 });
    assert.equal((await (await refresh).json()).status, 'working');
    await turn.getByText('The final answer', { exact: true }).waitFor();
    assert.equal(await turn.getByText('Working', { exact: true }).count(), 0);
  });
  test('opaque history cursors scoped reads ten-window cap and refresh', async ({ page }) => {
    const fixture = await installFixture(page, {
      conversationPage(url) {
        const token = url.searchParams.get('page_token') || '';
        const index = token.startsWith('older/') ? Number(token.slice(6)) : 0;
        const conversation = detail('owner-1');
        conversation.tasks[0].id = 'page-' + index;
        return {
          ...conversation,
          next_page_token: 'older/' + (index + 1),
          refresh_page_token: 'refresh/opaque+token',
        };
      },
    });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    for (let index = 0; index < 9; index++) {
      const load = page.getByRole('button', { name: 'Load more turns', exact: true });
      await load.click();
      await page.locator('#task-page-' + (index + 1)).waitFor({ state: 'attached' });
    }
    assert.equal(
      await page.getByRole('button', { name: 'Load more turns', exact: true }).count(),
      0,
    );
    assert(
      fixture.calls.some((c) => new URLSearchParams(c.search).get('page_token') === 'older/9'),
    );
    assert(
      fixture.calls
        .filter(
          (c) =>
            c.path === '/api/work-items/work-1/conversations/owner-1' &&
            !!new URLSearchParams(c.search).get('page_token'),
        )
        .every((c) => !new URLSearchParams(c.search).has('work_item_id')),
    );
    await page.waitForFunction(() => true); // Wait for the normal background refresh, not a synthetic invalidation.
    await new Promise((resolve) => setTimeout(resolve, 8500));
    assert(
      fixture.calls.some(
        (c) => new URLSearchParams(c.search).get('page_token') === 'refresh/opaque+token',
      ),
    );

    const wrongScopeRead = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return url.pathname === '/api/work-items/wrong/conversations/owner-1' && !url.searchParams.has('work_item_id');
    });
    await page.goto(origin + '/work-items/wrong/conversations/owner-1');
    assert.equal((await wrongScopeRead).status(), 404);
    await page.locator('#task-page-9').waitFor({ state: 'detached' });
  });
  test('initial following unread prompt jump and contained deep-link scroll', async ({ page }) => {
    const conversation = detail('owner-1');
    conversation.tasks = Array.from({ length: 14 }, (_, i) => ({
      id: 'long-' + i,
      context_id: 'owner-1',
      status: 'completed',
      content_truncated: i === 3,
      entries: [
        {
          id: 'text-' + i,
          role: 'agent',
          kind: 'message',
          text: ('Long transcript ' + i + ' with enough content to scroll. ').repeat(15),
        },
      ],
    }));
    const fixture = await installFixture(page, { conversation });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const region = page.getByRole('region', { name: 'Conversation transcript' });
    await page.locator('#task-long-13').waitFor({ state: 'attached' });
    await page.waitForFunction(() => {
      const r = document.querySelector('.transcript');
      return r.scrollHeight - r.clientHeight - r.scrollTop < 80;
    });
    await region.hover();
    await page.mouse.wheel(0, -100000);
    await page.waitForFunction(() => document.querySelector('.transcript').scrollTop < 200);
    fixture.conversations.get('owner-1').tasks.push({
      id: 'incoming',
      context_id: 'owner-1',
      status: 'completed',
      entries: [
        { id: 'incoming-text', role: 'agent', kind: 'message', text: 'New canonical content' },
      ],
    });
    await page
      .getByRole('button', { name: 'New messages · Jump to latest', exact: true })
      .waitFor({ timeout: 12000 });
    await page.getByRole('button', { name: 'New messages · Jump to latest', exact: true }).click();
    await page.waitForFunction(() => {
      const r = document.querySelector('.transcript');
      return r.scrollHeight - r.clientHeight - r.scrollTop < 80;
    });
    const readTurn = page.getByRole('link', { name: 'Read this turn', exact: true });
    assert.equal(await readTurn.getAttribute('href'), '/work-items/work-1/conversations/owner-1/turns/long-3');
    await readTurn.click();
    await page.locator('#task-long-3:focus').waitFor();
    await page.goto(origin + '/work-items/work-1/conversations/owner-1/turns/long-3');
    await page.locator('#task-long-3:focus').waitFor();
    assert.equal(await page.evaluate(() => window.scrollY), 0);
  });
  test('development proxy flushes POST SSE before request completion', async ({ page }) => {
    const dev = spawn(
      process.execPath,
      ['node_modules/vite/bin/vite.js', '--host', '127.0.0.1', '--port', '0'],
      {
        cwd: ROOT + 'web',
        env: { ...process.env, BRIQUETTES_API_ORIGIN: origin },
        stdio: ['ignore', 'pipe', 'pipe'],
      },
    );
    // Startup errors are reported by readiness; cleanup also handles spawn failure.
    const stopped = once(dev, 'exit').catch(() => {});
    dev.stdout.on('data', (chunk) => process.stdout.write(chunk));
    dev.stderr.on('data', (chunk) => process.stderr.write(chunk));
    try {
      const proxyOrigin = await waitForViteOrigin(dev, { timeoutMs: PROXY_STARTUP_TIMEOUT_MS });
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), PROXY_READ_TIMEOUT_MS);
      try {
        const response = await fetch(proxyOrigin + 'api/a2a', {
          method: 'POST',
          body: '{}',
          headers: { 'Content-Type': 'application/json' },
          signal: controller.signal,
        });
        assert(response.headers.get('content-type').includes('text/event-stream'));
        const reader = response.body.getReader();
        const chunk = await reader.read();
        assert(new TextDecoder().decode(chunk.value).includes('first-event'));
        await reader.cancel();
      } finally {
        clearTimeout(timer);
        controller.abort();
      }
    } finally {
      await stopViteServer(dev, stopped);
    }
  });
  test('structural accessibility desktop phone drawer and cancellation', async ({ page }) => {
    await installFixture(page);
    for (const path of [
      '/work-items/new',
      '/work-items/work-1/conversations/owner-1',
      '/work-items',
      '/work-items/work-1',
    ]) {
      await page.goto(origin + path);
      await page.locator('main h1').waitFor();
      const results = await new AxeBuilder({ page }).disableRules(['color-contrast']).analyze();
      assert.deepEqual(
        results.violations.map((v) => ({ id: v.id, nodes: v.nodes.map((n) => n.target) })),
        [],
        path,
      );
    }
    await workItemStatus(page).select('Canceled');
    assert.deepEqual(
      (await new AxeBuilder({ page }).disableRules(['color-contrast']).analyze()).violations.map(
        (v) => v.id,
      ),
      [],
    );
    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole('button', { name: 'Open navigation' }).click();
    assert.deepEqual(
      (await new AxeBuilder({ page }).disableRules(['color-contrast']).analyze()).violations.map(
        (v) => v.id,
      ),
      [],
    );
  });
  test('work item creation retries with the same request ID', async ({ page }) => {
    const fixture = await installFixture(page, { blockCreate: true, createStatus: 503 });
    await page.goto(origin + '/work-items/new');
    await page.getByRole('textbox', { name: 'Title', exact: true }).fill('Recover a work item');
    await page.getByRole('textbox', { name: 'Description', exact: true }).fill('First request');
    await page.getByRole('button', { name: 'Create work item', exact: true }).click();
    fixture.releaseCreate();
    await page.getByRole('alert').getByText('Creation unavailable').waitFor();
    fixture.createStatus = 200;
    await page.getByRole('button', { name: 'Create work item', exact: true }).click();
    await page.waitForURL('**/work-items/created-work-1');
    const creates = fixture.calls
      .filter((c) => c.path === '/api/work-items' && c.method === 'POST')
      .map((c) => JSON.parse(c.body));
    assert.equal(creates.length, 2);
    assert.equal(creates[0].request_id, creates[1].request_id);
    assert.equal(
      fixture.calls.filter(
        (c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage',
      ).length,
      0,
    );
  });
  test('edit recovery protects newer drafts and is consumed after retry', async ({ page }) => {
    const fixture = await installFixture(page, { sendStatus: 409 });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.fill('Rejected draft');
    await input.press('Enter');
    const edit = page.getByRole('button', { name: 'Edit message', exact: true });
    await edit.waitFor();
    await input.fill('Newer draft');
    await edit.click();
    assert.equal(await input.inputValue(), 'Newer draft');
    await page
      .getByText('A newer draft is already open. Copy the message above to keep both drafts.', {
        exact: true,
      })
      .waitFor();
    await input.fill('');
    await edit.click();
    await page.waitForFunction(
      () => document.querySelector('#foreman-message').value === 'Rejected draft',
    );
    await input.fill('Edited draft');
    await input.press('Enter');
    await edit.waitFor();
    await edit.click();
    await page.waitForFunction(
      () => document.querySelector('#foreman-message').value === 'Edited draft',
    );
    const sends = fixture.calls.filter(
      (c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage',
    );
    assert.equal(sends.length, 2);
    assert.equal(
      JSON.parse(sends[0].body).params.message.messageId,
      JSON.parse(sends[1].body).params.message.messageId,
    );
    fixture.sendStatus = 200;
    await input.press('Enter');
    await edit.waitFor({ state: 'hidden' });
    await page
      .getByRole('link', { name: /^Work items\b/ })
      .first()
      .click();
    await page
      .getByRole('navigation', { name: 'Recent work items' })
      .getByRole('link', { name: 'Fix worker recovery' })
      .click();
    await page.getByRole('link', { name: 'Talk to foreman' }).click();
    await input.waitFor();
    assert.equal(await input.inputValue(), '');
  });
  test('equal text stays distinct and ordinary continuation keeps task identity', async ({ page }) => {
    const conversation = detail('owner-1');
    conversation.tasks[0].status = 'input_required';
    const fixture = await installFixture(page, { conversation });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.fill('Same text');
    await input.press('Enter');
    await page.waitForFunction(() => !document.querySelector('.status-sending'));
    const first = fixture.calls.find(
      (c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage',
    );
    assert.equal(JSON.parse(first.body).params.message.taskId, 'message-1');
    await input.fill('Same text');
    await input.press('Enter');
    await page.waitForFunction(() => document.querySelectorAll('.entry-user').length >= 2);
    const sends = fixture.calls
      .filter((c) => c.path === '/api/a2a' && JSON.parse(c.body).method === 'SendMessage')
      .map((c) => JSON.parse(c.body).params.message);
    assert.equal(sends.length, 2);
    assert.notEqual(sends[0].messageId, sends[1].messageId);
    assert.equal(await page.getByText('Same text', { exact: true }).count(), 2);
  });
  test('closure pending blocks dismissal and failure refreshes saved status', async ({ page }) => {
    const fixture = await installFixture(page, { blockCancel: true, cancelStatus: 503 });
    await page.goto(origin + '/work-items/work-1');
    await workItemStatus(page).select('Canceled');
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: 'Cancel work item', exact: true }).click();
    await dialog.getByRole('button', { name: 'Requesting…', exact: true }).waitFor();
    await page.keyboard.press('Escape');
    assert(await dialog.isVisible());
    fixture.releaseCancel();
    await dialog.waitFor({ state: 'hidden' });
    await page.getByRole('status').filter({ hasText: 'Could not confirm the request' }).waitFor();
    await workItemStatus(page).open.waitFor();
    fixture.cancelStatus = 202;
    await workItemStatus(page).select('Canceled');
    await dialog.getByRole('button', { name: 'Cancel work item', exact: true }).click();
    await dialog.waitFor({ state: 'hidden' });
    await workItemStatus(page).result('Canceled').waitFor();
  });
  test('stream reconnect reads canonical history before resubscription', async ({ page }) => {
    const conversation = detail('owner-1');
    conversation.tasks[0].status = 'working';
    let connections = 0;
    const fixture = await installFixture(page, {
      conversation,
      onSubscribe(control) {
        connections++;
        if (connections === 2) control.conversations.get('owner-1').tasks[0].status = 'completed';
        return {
          task: {
            id: 'message-1',
            contextId: 'owner-1',
            status: { state: connections === 2 ? 'TASK_STATE_COMPLETED' : 'TASK_STATE_WORKING' },
            history: [],
          },
        };
      },
    });
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByText('Live updates interrupted · checking state', { exact: true }).waitFor();
    await page.waitForFunction(
      () =>
        document.querySelector('.status-completed') && !document.querySelector('.status-working'),
      {},
      { timeout: 10000 },
    );
    const subscriptions = fixture.calls
      .map((call, index) => ({ call, index }))
      .filter(({ call }) => call.path === '/api/a2a');
    assert.equal(subscriptions.length, 2);
    assert(
      fixture.calls
        .slice(subscriptions[0].index + 1, subscriptions[1].index)
        .some((c) => c.path === '/api/work-items/work-1/conversations/owner-1'),
    );
    await page
      .getByRole('link', { name: /^Work items\b/ })
      .first()
      .click();
    await new Promise((resolve) => setTimeout(resolve, 2500));
    assert.equal(connections, 2);
  });
  test('responsive pane transitions overflow and reduced phone viewport', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    await page.getByRole('heading', { name: 'Fix worker recovery', exact: true }).waitFor();
    for (const width of [1440, 1051, 1050, 1049, 761, 760, 759, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 });
      assert.equal(
        await page.locator('.context-panel').isVisible(),
        width > 1050,
        'team panel at ' + width,
      );
      assert.equal(await page.locator('.sidebar').isVisible(), width > 760, 'sidebar at ' + width);
      assert.equal(
        await page.getByRole('button', { name: 'Open navigation' }).isVisible(),
        width <= 760,
        'navigation at ' + width,
      );
      assert(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
        'overflow at ' + width,
      );
    }
    await page.setViewportSize({ width: 390, height: 500 });
    const input = page.getByRole('textbox', { name: 'Message the foreman' });
    await input.focus();
    const bounds = await input.boundingBox();
    assert(bounds.y >= 0 && bounds.y + bounds.height <= 500, 'composer fits a reduced viewport');
    await page.keyboard.type('Retained while resizing');
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(await input.inputValue(), 'Retained while resizing');
  });
  test('keyboard dialog focus remains trapped and returns to trigger', async ({ page }) => {
    await installFixture(page);
    await page.goto(origin + '/work-items/work-1');
    const trigger = workItemStatus(page).open;
    await trigger.focus();
    await page.keyboard.press('Enter');
    await page.keyboard.press('Tab');
    const current = page.getByRole('button', { name: 'Open', exact: true });
    await current.and(page.locator(':focus')).waitFor();
    assert.equal(await current.getAttribute('aria-current'), 'true');
    await page.keyboard.press('Tab');
    const completed = page.getByRole('button', { name: 'Completed', exact: true });
    await completed.and(page.locator(':focus')).waitFor();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog');
    await dialog.waitFor();
    for (let index = 0; index < 10; index++) {
      assert(await dialog.evaluate((el) => el.contains(document.activeElement)));
      await page.keyboard.press(index < 5 ? 'Tab' : 'Shift+Tab');
    }
    await page.keyboard.press('Escape');
    await dialog.waitFor({ state: 'hidden' });
    // Joinery restores opener focus in a task after the dialog is removed.
    await page.waitForFunction(
      (el) => el === document.activeElement,
      await trigger.elementHandle(),
    );
    assert(await trigger.evaluate((el) => el === document.activeElement));
  });
  test('a delegate named foreman stays read-only', async ({ page }) => {
    const fixture = await installFixture(page);
    fixture.item.experts.foreman = fixture.item.experts.spec;
    delete fixture.item.experts.spec;
    fixture.conversations.set('expert-1', { ...detail('expert-1'), expert_id: 'foreman' });
    await page.goto(origin + '/work-items/work-1/conversations/expert-1');
    await page.getByText('Read-only expert conversation').waitFor();
    assert.equal(await page.getByRole('textbox', { name: 'Message the foreman' }).count(), 0);
    await page.getByRole('link', { name: 'Return to foreman' }).click();
    await page.getByRole('textbox', { name: 'Message the foreman' }).waitFor();
  });
  test('unfamiliar expert appears pending and gains a scoped conversation link', async ({ page }) => {
    const fixture = await installFixture(page);
    const pending = fixture.item.experts.review;
    fixture.item.experts = {};
    await page.goto(origin + '/work-items');
    const agents = page.locator('.mini-team');
    await agents.locator('[title="Foreman"]').waitFor();
    assert.equal(await agents.locator('[data-slot="avatar"]').count(), 1);

    const expertName = 'release-engineer';
    const sessionID = 'release-session';
    fixture.item.experts[expertName] = pending;
    fixture.conversations.set(sessionID, { ...detail(sessionID), expert_id: expertName, is_foreman: false, tasks: [] });
    await page.reload();
    await agents.locator('[title="Release Engineer (Pending)"]').waitFor();
    await agents.getByText('1 pending', { exact: true }).waitFor();

    await page.goto(origin + '/work-items/work-1/conversations/owner-1');
    const team = page.getByRole('complementary', { name: 'Team and work' });
    const member = team.locator('.team-member').filter({ hasText: 'Release Engineer' });
    await member.getByText('Pending', { exact: true }).waitFor();
    await member.locator('.team-avatar svg').waitFor();
    assert.equal(await member.getByRole('link').count(), 0);

    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole('button', { name: 'Show team' }).click();
    const mobileMember = page
      .getByRole('dialog', { name: 'Team' })
      .locator('.team-member')
      .filter({ hasText: 'Release Engineer' });
    await mobileMember.getByText('Pending', { exact: true }).waitFor();
    await mobileMember.locator('.team-avatar svg').waitFor();

    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(origin + '/work-items/work-1');
    const lane = page.locator('.swim-lane').filter({ hasText: 'Release Engineer' });
    await lane.getByText('Pending', { exact: true }).waitFor();
    await lane.locator('.team-avatar svg').waitFor();
    assert.equal(await lane.getByRole('link').count(), 0);
    assert.equal(await page.locator('.swim-lane').count(), 2);

    pending.session_id = sessionID;
    const conversation = lane.getByRole('link', { name: 'Release Engineer', exact: true });
    await conversation.waitFor({ timeout: 12000 });
    await lane.getByText('No agent message visible yet', { exact: true }).waitFor();
    assert(
      fixture.calls.some(
        (c) =>
          c.path === '/api/work-items/work-1/conversations/' + sessionID &&
          !new URLSearchParams(c.search).has('work_item_id'),
      ),
    );
    await conversation.click();
    await page.getByRole('heading', { name: 'Release Engineer conversation' }).waitFor();
    assert.equal(new URL(page.url()).search, '');
    await page.getByRole('heading', { name: 'No messages yet' }).waitFor();
    await team.getByRole('link', { name: /Release Engineer/ }).waitFor();
    assert.equal(await team.locator('.team-member').count(), 2);
  });
  test('sandbox absent empty lifecycle and public error remain distinct', async ({ page }) => {
    const fixture = await installFixture(page);
    delete fixture.item.sandbox;
    await page.goto(origin + '/work-items/work-1');
    const facts = page.locator('.brief-facts');
    await facts.getByText('Not requested', { exact: true }).waitFor();
    fixture.item.sandbox = { error: 'Preparation could not be confirmed' };
    await page.reload();
    await facts.getByText('Unknown', { exact: true }).waitFor();
    await facts.getByText('Sandbox: Preparation could not be confirmed', { exact: true }).waitFor();
    fixture.item.sandbox = { status: 'deleting' };
    await page.reload();
    await facts.getByText('Deleting', { exact: true }).waitFor();
    fixture.item.sandbox = { status: 'deleted' };
    await page.reload();
    await facts.getByText('Deleted', { exact: true }).waitFor();
  });
  for (const state of ['empty', 'loading', 'error'])
    test(state + ' state', async ({ page }) => {
      await installFixture(page, { state });
      await page.goto(origin + '/work-items');
      await page
        .getByText(
          state === 'empty'
            ? 'A clear factory floor'
            : state === 'loading'
              ? 'Loading work items…'
              : 'Briquettes is unavailable',
          { exact: true },
        )
        .first()
        .waitFor();
    });
});
