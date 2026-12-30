import assert from 'node:assert/strict';
import AxeBuilder from '@axe-core/playwright';
import { mkdir, writeFile } from 'node:fs/promises';
import { expect } from 'playwright/test';
import { test } from './release-browser-test.mjs';
import { installAgentFixture, agentProfile, AGENT_ID, ARCHIVED_ID } from './agent-fixture.mjs';
import { installSessionFixture } from './session-fixture.mjs';
import { WorkspaceFixtureState } from './workspace-fixture.mjs';

async function checkAvatarEdges(page) {
  const avatar = page.locator('.agent-card .agent-avatar').first();
  await expect(avatar).toBeVisible();
  assert.equal(
    await avatar.evaluate((element) => getComputedStyle(element, '::after').content),
    'none',
  );
  await expect(avatar.locator('[data-slot="avatar-fallback"]')).toHaveCSS(
    'background-color',
    'rgba(0, 0, 0, 0)',
  );
}

for (const [theme, selected] of [
  ['light', 'rgb(246, 231, 224)'],
  ['dark', 'rgb(57, 39, 36)'],
]) {
  test(`Agent avatars and selection have clean edges in ${theme}`, async ({
    host,
    page,
  }, testInfo) => {
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.emulateMedia({ colorScheme: theme, reducedMotion: 'reduce' });
    await installAgentFixture(page);
    await installSessionFixture(page, host.origin, ['/agents']);
    await page.goto(host.origin + '/agents');
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);

    await checkAvatarEdges(page);

    const navigation = page.getByRole('navigation', { name: 'Workspace', exact: true });
    const activeFilter = page.getByRole('radio', { name: /^Active/, checked: true });
    for (const control of [
      navigation.getByRole('link', { name: 'Agents', exact: true }),
      activeFilter,
    ]) {
      await expect(control).toHaveCSS('background-color', selected);
      await expect(control).toHaveCSS('box-shadow', 'none');
    }
    const account = page.getByRole('button', { name: 'Account', exact: true });
    await expect(account).toBeInViewport({ ratio: 1 });
    await page.screenshot({ path: testInfo.outputPath(`agents-${theme}.png`) });
    await page.keyboard.press('Tab');
    await activeFilter.focus();
    await expect(activeFilter).toHaveCSS('outline-style', 'solid');
    await account.click();
    const signOut = page.getByRole('button', { name: 'Sign out', exact: true });
    await expect(signOut).toBeInViewport({ ratio: 1 });
    await page.screenshot({ path: testInfo.outputPath(`agents-account-${theme}.png`) });
  });
}

function captureDirectoryPage(page, { width, output, evidence }) {
  return async (label) => {
    await page.evaluate(() => document.fonts.ready);
    if (width > 760) {
      const account = page.getByRole('button', { name: 'Account', exact: true });
      await expect(account).toBeInViewport({ ratio: 1 });
    }
    const appearances = await page
      .locator('.agent-avatar [data-slot="avatar-fallback"]')
      .evaluateAll((avatars) =>
        avatars.map((avatar) => ({
          text: avatar.textContent.trim(),
          color: getComputedStyle(avatar).color,
          background: getComputedStyle(avatar).backgroundColor,
        })),
      );
    assert.ok(
      appearances.length > 0 &&
        appearances.every((avatar) => avatar.text && avatar.color !== avatar.background),
      'derived avatar monograms remain visible',
    );
    const file = label + '-' + width + '.png';
    await page.screenshot({
      path: new URL(file, output).pathname,
      fullPage: true,
      animations: 'disabled',
    });
    evidence.push({ file, label, width, path: new URL(page.url()).pathname });
    assert.ok(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      'no horizontal page overflow',
    );
  };
}

function directoryHeading(page) {
  return page.locator('[data-jn-page-title]').evaluate((title) => {
    const rect = title.getBoundingClientRect();
    const style = getComputedStyle(title);
    const frame = title.closest('[data-jn-page]').getBoundingClientRect();
    const toolbarElement = document.querySelector('.directory-toolbar');
    const toolbar = toolbarElement.getBoundingClientRect();
    const toolbarStyle = getComputedStyle(toolbarElement);
    const search = document.querySelector('.directory-search').getBoundingClientRect();
    return {
      x: rect.x,
      y: rect.y,
      font: style.font,
      frameWidth: frame.width,
      toolbarWidth: toolbar.width,
      toolbarTop: toolbar.y,
      toolbarBorder: toolbarStyle.borderBottomWidth,
      searchWidth: search.width,
      searchOffset: search.x - toolbar.x,
      searchTop: search.y,
    };
  });
}

async function selectDirectoryFilter(page, name, { searchLabel, card, count }) {
  const filters = page.locator('.directory-filters');
  const tab = filters.getByRole('radio', { name: new RegExp('^' + name) });
  await tab.click();
  await page.getByRole('textbox', { name: searchLabel }).focus();
  await page.mouse.move(0, 0);
  assert.equal(await tab.getAttribute('aria-checked'), 'true', `${name} stays selected`);
  assert.equal(await filters.getByRole('radio', { checked: true }).count(), 1);
  assert.equal(await page.locator(card).count(), count);
  // Allow Joinery's color transitions to finish after the selection changes.
  await filters.evaluate(async (group) => {
    await Promise.allSettled(group.getAnimations({ subtree: true }).map((a) => a.finished));
  });
  assert.equal(
    await tab.evaluate((element) => getComputedStyle(element).backgroundColor),
    'rgb(246, 231, 224)',
    `${name} stays highlighted after focus leaves`,
  );
  assert.ok(
    (
      await filters
        .getByRole('radio', { checked: false })
        .evaluateAll((items) => items.map((item) => getComputedStyle(item).backgroundColor))
    ).every((background) => background === 'rgba(0, 0, 0, 0)'),
    'unselected filters have no highlight',
  );
}

function directoryCard(page) {
  return page
    .locator('.directory-card')
    .first()
    .evaluate((card) => {
      const rect = card.getBoundingClientRect();
      const title = card.querySelector('h2').getBoundingClientRect();
      const description = card
        .querySelector('[data-slot="card-description"]')
        .getBoundingClientRect();
      const footer = card.querySelector('[data-slot="card-footer"]').getBoundingClientRect();
      const badge = card.querySelector('.status-pill');
      const badgeStyle = getComputedStyle(badge);
      const actionStyle = getComputedStyle(card.querySelector('.directory-card-action'));
      return {
        width: rect.width,
        height: rect.height,
        titleTop: title.y - rect.y,
        descriptionTop: description.y - rect.y,
        footerTop: footer.y - rect.y,
        badgeHeight: badge.getBoundingClientRect().height,
        badgeFont: badgeStyle.font,
        badgePadding: badgeStyle.padding,
        badgeRadius: badgeStyle.borderRadius,
        actionFont: actionStyle.font,
        actionGap: actionStyle.gap,
        columns: getComputedStyle(card.parentElement).gridTemplateColumns.split(' ').length,
      };
    });
}

async function openAgentDirectory(page, host, width) {
  await page.goto(host.origin + '/work-items');
  await page.getByRole('heading', { name: 'Work in motion.', exact: true }).waitFor();
  await page.evaluate(() => document.fonts.ready);
  const workHeading = await directoryHeading(page);
  const workCard = await directoryCard(page);
  assert.equal(workHeading.toolbarBorder, '1px', 'directory toolbar has a divider');
  for (const [name, count] of [
    ['Completed', 0],
    ['Canceled', 0],
    ['All work', 1],
    ['Open', 1],
    ['Open', 1],
  ]) {
    await selectDirectoryFilter(page, name, {
      searchLabel: 'Search work items',
      card: '.work-card',
      count,
    });
  }
  if (width < 760) {
    await page.getByRole('button', { name: 'Open navigation' }).click();
  }
  await page.getByRole('link', { name: 'Agents', exact: true }).click();
  await page.getByRole('heading', { name: 'Agents.', exact: true }).waitFor();
  await page.getByRole('heading', { name: 'Atlas Research' }).waitFor();
  await checkDirectoryLayout(page, width, { workHeading, workCard });
  return workHeading;
}

async function checkDirectoryLayout(page, width, { workHeading, workCard }) {
  assert.deepEqual(
    await directoryHeading(page),
    workHeading,
    'Workspace directories share heading alignment and typography',
  );
  assert.deepEqual(
    await directoryCard(page),
    workCard,
    'Workspace directories share card geometry and status badge styling',
  );
  if (width <= 768) {
    assert.equal(
      workHeading.searchWidth,
      workHeading.toolbarWidth,
      'narrow search fills the toolbar',
    );
    assert.equal(workHeading.searchOffset, 0, 'narrow search aligns with the page gutter');
  }
  for (const [name, count] of [
    ['Archived', 1],
    ['Active', 2],
    ['Active', 2],
  ]) {
    await selectDirectoryFilter(page, name, {
      searchLabel: 'Search agents',
      card: '.agent-card',
      count,
    });
  }
}

async function checkAgentCardAppearance(page, width, capture) {
  assert.equal(await page.locator('.agent-card').count(), 2);
  await capture('directory');
  const cardTheme = await page
    .locator('.agent-card')
    .first()
    .evaluate((card) => {
      const footer = card.querySelector('[data-slot="card-footer"]');
      const top = card.querySelector('.directory-card-top');
      const badge = top.querySelector('.status-pill');
      return {
        footerBackground: getComputedStyle(footer).backgroundColor,
        footerPadding: getComputedStyle(footer).paddingLeft,
        badgeRight: badge.getBoundingClientRect().right,
        topRight: top.getBoundingClientRect().right,
        columns: getComputedStyle(card.parentElement).gridTemplateColumns.split(' ').length,
      };
    });
  assert.equal(cardTheme.footerBackground, 'rgba(0, 0, 0, 0)', 'no Joinery muted footer band');
  assert.equal(cardTheme.footerPadding, '0px', 'no nested card inset');
  assert.ok(
    Math.abs(cardTheme.badgeRight - cardTheme.topRight) < 1,
    'status is at the card top right',
  );
  assert.equal(
    cardTheme.columns,
    width === 1440 ? 3 : 1,
    'directory columns based on available width',
  );
}

async function searchAndOpenAgent(page) {
  await page.getByRole('textbox', { name: 'Search agents' }).fill('not here');
  await page.getByRole('heading', { name: 'No agents found' }).waitFor();
  for (const name of ['Atlas Research', 'atlas-research']) {
    await page.getByRole('textbox', { name: 'Search agents' }).fill(name);
    await page.getByRole('heading', { name: 'Atlas Research', exact: true }).waitFor();
    assert.equal(await page.locator('.agent-card').count(), 1, name);
  }
  await page.getByRole('textbox', { name: 'Search agents' }).fill('OPENAI');
  assert.equal(await page.locator('.agent-card').count(), 2);
  await page.getByRole('textbox', { name: 'Search agents' }).fill('');
  await page.getByRole('radio', { name: /^Archived/ }).click();
  assert.equal(await page.locator('.agent-card').count(), 1);
  assert.ok(
    (
      await page.getByRole('link', { name: 'Atlas Research', exact: true }).getAttribute('href')
    ).endsWith(ARCHIVED_ID),
  );
  await page.getByRole('radio', { name: /^Active/ }).click();
  assert.equal(await page.locator('.agent-card').count(), 2);
  await page.getByRole('link', { name: 'Atlas Research', exact: true }).first().click();
  assert.equal(new URL(page.url()).pathname, '/agents/' + AGENT_ID);
  await page.getByRole('heading', { name: 'Atlas Research', exact: true }).waitFor();
}

function profileLayout(page) {
  return page.evaluate(() => {
    const sidebar = document.querySelector('.agent-runtime');
    const documentBody = document.querySelector('.agent-document');
    const avatar = document.querySelector('.agent-profile-heading .agent-avatar');
    const title = document.querySelector('.agent-title');
    const runtimeHeading = document.querySelector('.agent-runtime .agent-section-heading');
    const promptHeading = document.querySelector('#agent-instructions .agent-section-heading');
    const runtimeCard = document.querySelector('.agent-runtime-card');
    const promptCard = document.querySelector('#agent-instructions .agent-reader');
    return {
      sidebar: sidebar.getBoundingClientRect().toJSON(),
      document: documentBody.getBoundingClientRect().toJSON(),
      position: getComputedStyle(sidebar).position,
      avatarOffset: avatar.getBoundingClientRect().top - title.getBoundingClientRect().top,
      titleTop: title.getBoundingClientRect().top,
      sectionHeadingOffset:
        runtimeHeading.getBoundingClientRect().top - promptHeading.getBoundingClientRect().top,
      sectionCardOffset:
        runtimeCard.getBoundingClientRect().top - promptCard.getBoundingClientRect().top,
    };
  });
}

async function checkProfileLayout(page, width, workHeading, capture) {
  await capture('profile');
  const layout = await profileLayout(page);
  assert.ok(Math.abs(layout.avatarOffset) < 1, 'profile avatar is top-aligned with the title');
  assert.equal(
    layout.titleTop,
    workHeading.y,
    'profile title starts at the directory heading height',
  );
  if (width === 1440) {
    assert.ok(Math.abs(layout.sectionHeadingOffset) < 1, 'runtime and prompt headings align');
    assert.ok(Math.abs(layout.sectionCardOffset) < 1, 'runtime and prompt cards align');
    assert.equal(layout.position, 'sticky');
    assert.ok(layout.sidebar.x > layout.document.right, 'desktop sidebar is on the right');
  } else {
    assert.ok(layout.sidebar.bottom <= layout.document.y, 'runtime precedes narrow document');
  }
  assert.deepEqual(
    (await new AxeBuilder({ page }).disableRules(['color-contrast']).analyze()).violations.map(
      (v) => ({ id: v.id, nodes: v.nodes.map((n) => n.target) }),
    ),
    [],
  );
}

async function expandInstructions(page, capture) {
  await page.getByRole('link', { name: 'Instructions', exact: true }).click();
  await page.getByRole('button', { name: /research-handbook/ }).click();
  await page.getByRole('heading', { name: 'Evidence standards' }).waitFor();
  assert.equal(await page.locator('.agent-reader script').count(), 0);
  await capture('instructions-expanded');
}

async function checkCapabilities(page, capture) {
  await page.getByRole('link', { name: 'Capabilities', exact: true }).click();
  const toolGroup = page.getByRole('button', { name: /workspace-tools/ });
  assert.equal(await toolGroup.getAttribute('aria-expanded'), 'true');
  await toolGroup.click();
  assert.equal(await toolGroup.getAttribute('aria-expanded'), 'false');
  await toolGroup.click();
  await page
    .getByText('Read authoritative documentation for the current project.', { exact: true })
    .waitFor();
  await capture('capabilities-expanded');
  await page.getByRole('button', { name: /research-tools/ }).click();
  await page.getByText('All current and future tools are selected.', { exact: true }).waitFor();
}

async function checkNetworkPolicies(page, capture) {
  await page.getByRole('link', { name: 'Network access', exact: true }).click();
  const networkGroup = page.getByRole('button', { name: 'documentation', exact: true });
  assert.equal(await networkGroup.getAttribute('aria-expanded'), 'true');
  await networkGroup.click();
  assert.equal(await networkGroup.getAttribute('aria-expanded'), 'false');
  await networkGroup.click();
  await page.getByText('https://docs.example.com', { exact: true }).waitFor();
  await capture('network-expanded');
  assert.equal(
    await page
      .getByRole('button', { name: 'documentation-mirror', exact: true })
      .getAttribute('aria-expanded'),
    'true',
  );
  await page
    .getByText('Policy details unavailable. The declared additional grant is retained.', {
      exact: true,
    })
    .waitFor();
}

async function checkUnavailableProfiles(page, host, capture) {
  await page.goto(host.origin + '/agents/' + ARCHIVED_ID);
  await page.getByText('A previous revision was prepared.', { exact: false }).waitFor();
  await capture('archived-failed-update');
  await page.getByRole('link', { name: 'All agents', exact: true }).click();
  await page.getByRole('link', { name: 'Lumen', exact: true }).click();
  await page.getByText('Agent configuration unavailable.', { exact: true }).waitFor();
}

async function checkAgentProfilesAtWidth(browser, host, { width, output, evidence }) {
  const context = await browser.newContext({
    viewport: { width, height: 1000 },
    colorScheme: 'light',
  });
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await installAgentFixture(page);
  await installSessionFixture(page, host.origin, ['/work-items', '/agents/' + ARCHIVED_ID]);
  const capture = captureDirectoryPage(page, { width, output, evidence });
  try {
    const workHeading = await openAgentDirectory(page, host, width);
    if (width === 1920) {
      return;
    }
    await checkAgentCardAppearance(page, width, capture);
    await searchAndOpenAgent(page);
    await checkProfileLayout(page, width, workHeading, capture);
    await expandInstructions(page, capture);
    await checkCapabilities(page, capture);
    await checkNetworkPolicies(page, capture);
    await checkUnavailableProfiles(page, host, capture);
    assert.deepEqual(errors, []);
    console.log('PASS Agent directory/profile navigation and layouts at ' + width);
  } finally {
    await context.close();
  }
}

async function assertNameFits(longPage, selector) {
  assert.ok(
    await longPage.locator(selector).evaluateAll(
      (elements) =>
        elements.length > 0 &&
        elements.every((element) => {
          const rect = element.getBoundingClientRect();
          return (
            rect.left >= 0 && rect.right <= innerWidth && element.scrollWidth <= element.clientWidth
          );
        }),
    ),
    selector + ' contains the complete name without clipping',
  );
  assert.ok(
    await longPage.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
    'long identity does not overflow the page',
  );
}

async function captureLongName(page, output, evidence, { label, path }) {
  const file = label + '-390.png';
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({
    path: new URL(file, output).pathname,
    fullPage: true,
    animations: 'disabled',
  });
  evidence.push({ file, label, width: 390, path });
}

async function checkLongAgentName(browser, host, output, evidence) {
  // Kubernetes accepts a 63-character deployed name with no word boundaries.
  const longProfile = structuredClone(agentProfile);
  longProfile.summary.name = 'a'.repeat(63);
  const longPage = await browser.newPage({ viewport: { width: 390, height: 844 } });
  await installAgentFixture(longPage, { profile: longProfile });
  await longPage.goto(host.origin + '/agents');
  const longHeading = longPage.getByRole('heading', { name: /^Aa+$/ });
  await longHeading.waitFor();
  await assertNameFits(longPage, '.agent-card h2');
  await captureLongName(longPage, output, evidence, {
    label: 'long-name-directory',
    path: '/agents',
  });
  await longHeading.getByRole('link').click();
  await longPage.getByRole('heading', { name: /^Aa+$/ }).waitFor();
  await assertNameFits(longPage, '.agent-title h1');
  await assertNameFits(longPage, '.deployed-name');
  await captureLongName(longPage, output, evidence, {
    label: 'long-name-profile',
    path: '/agents/' + AGENT_ID,
  });
  await longPage.close();
  console.log('PASS Agent 63-character identity wraps on mobile cards and profiles');
}

async function checkAgentDirectoryStates(browser, host) {
  for (const [state, label] of [
    [WorkspaceFixtureState.Empty, 'No agents found'],
    [WorkspaceFixtureState.Error, 'Briquettes is unavailable'],
    [WorkspaceFixtureState.Loading, 'Loading agents…'],
  ]) {
    const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await installAgentFixture(page, { state: state.value });
    await page.goto(host.origin + '/agents');
    await page.getByText(label, { exact: true }).waitFor();
    await page.close();
    console.log('PASS Agent ' + state.value + ' state');
  }
  const page = await browser.newPage();
  await installAgentFixture(page);
  await page.goto(host.origin + '/agents/99999999-9999-4999-8999-999999999999');
  await page.getByRole('heading', { name: 'Agent not found' }).waitFor();
  await page.close();
}

test('Agent profiles and directory', async ({ host, browser }) => {
  const output = new URL('../test-results/agent-profiles/', import.meta.url);
  await mkdir(output, { recursive: true });
  const evidence = [];
  for (const width of [1920, 1440, 768, 390]) {
    await checkAgentProfilesAtWidth(browser, host, { width, output, evidence });
  }
  await checkLongAgentName(browser, host, output, evidence);
  await checkAgentDirectoryStates(browser, host);
  await writeFile(
    new URL('manifest.json', output),
    JSON.stringify(
      { application: 'Running production Ember app with REST fixtures', evidence },
      null,
      2,
    ) + '\n',
  );
});
