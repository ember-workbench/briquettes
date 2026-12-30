import { readFile, mkdir, writeFile } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { releaseHost, ROOT } from './release-host.mjs';
import { launchBrowser } from './browser-runtime.mjs';
import { installFixture } from './workspace-fixture.mjs';
import { agentProfile } from './agent-fixture.mjs';

const phase = process.env.CAPTURE_PHASE || 'after';
assert.ok(['before', 'after'].includes(phase), 'CAPTURE_PHASE must be before or after');
const output = new URL(
  '../../.scratch/agent-profiles/evidence/visual-follow-up/' + phase + '/',
  import.meta.url,
);
await mkdir(output, { recursive: true });
const referenceOutput = new URL('../reference/', output);
await mkdir(referenceOutput, { recursive: true });
const html = await readFile(ROOT + '.scratch/agent-profiles/prototype.html', 'utf8');
const models = vm.runInNewContext(
  html.slice(html.indexOf('const agents=['), html.indexOf('const esc=')) + ';agents',
);
function fixtureInstructions(a) {
  // The authored study uses headings, paragraphs and lists; convert only that fixture vocabulary.
  return {
    body: a.prompt
      ? a.prompt
          .replace(/<h2>(.*?)<\/h2>/g, '## $1\n\n')
          .replace(/<h3>(.*?)<\/h3>/g, '### $1\n\n')
          .replace(/<li>(.*?)<\/li>/g, '- $1\n')
          .replace(/<p>(.*?)<\/p>/g, '$1\n\n')
          .replace(/<[^>]+>/g, '')
      : '',
    library: '',
    key: '',
    available: !!a.prompt,
  };
}

const profiles = models.map((a, i) => {
  const p = structuredClone(agentProfile);
  p.summary = {
    ...p.summary,
    id: `11111111-1111-4111-8111-${String(i + 1).padStart(12, '0')}`,
    name: a.slug,
    description: a.description,
    archived: a.status === 'Archived',
    readiness: {
      Ready: 'ready',
      'Needs attention': 'failed',
      Preparing: 'pending',
      Unknown: 'unknown',
      Archived: 'unknown',
    }[a.status],
    harness: a.harness,
    provider: a.provider,
    model: a.model,
  };
  p.configuration_available = a.prompt !== null;
  p.instructions = fixtureInstructions(a);
  p.skills = a.skills || [];
  p.tool_servers = (a.tools || []).map((t) => ({
    name: t.name,
    available: true,
    all_tools: !!t.all,
    require_approval: !!t.approval,
    tools: t.items.map(([name, description]) => ({ name, description, available: true })),
  }));
  p.prompt_sources = (a.support || []).map((s) => ({
    name: s.name,
    alias: '',
    available: true,
    entries: [{ body: s.body.replace(/<[^>]+>/g, ''), key: '' }],
  }));
  p.subagents = (a.subagents || []).map(([alias, target, mode]) => ({
    alias,
    target,
    mode,
    available: true,
  }));
  p.network_policies = a.network.map((n) => ({
    name: n.name,
    available: true,
    destinations: n.origins.map(([origin, headers]) => ({ origin, headers })),
  }));
  p.notices = [];
  p.previous_revision_prepared = !!a.previous;
  return p;
});
async function openDisclosures(page, reference) {
  if (reference) {
    await page.locator('details').evaluateAll((nodes) => nodes.forEach((n) => (n.open = true)));
    return;
  }
  for (const disclosure of await page.locator('.agent-disclosure').all()) {
    const trigger = disclosure.locator('[data-slot="collapsible-trigger"]');
    if ((await trigger.getAttribute('aria-expanded')) === 'false') {
      await trigger.click();
    }
  }
}

function visualSelectors(reference) {
  return reference
    ? {
        page: '.page',
        card: '.card',
        cardTop: '.card-top',
        footer: '.card-foot',
        search: '.search',
        avatar: '.avatar',
        profileTitle: '.hero-name h1',
        reader: '.reader',
        readerParagraph: '.reader p',
        runtime: '.runtime-vertical',
        sidebar: '.doc-aside',
      }
    : {
        page: '.agent-page',
        card: '.agent-card',
        cardTop: '.directory-card-top',
        footer: '[data-slot="card-footer"]',
        search: '.directory-search',
        avatar: '.agent-avatar',
        profileTitle: '.agent-title h1',
        reader: '.agent-reader',
        readerParagraph: '.agent-reader .markdown p',
        runtime: '.agent-runtime-card',
        sidebar: '.agent-runtime',
      };
}

function measureVisuals(page, reference) {
  return page.evaluate((selectors) => {
    return Object.fromEntries(
      Object.entries(selectors).map(([key, selector]) => {
        const element = document.querySelector(selector);
        if (!element) {
          return [key, null];
        }
        const style = getComputedStyle(element),
          rect = element.getBoundingClientRect();
        return [
          key,
          {
            x: rect.x,
            y: rect.y,
            width: rect.width,
            height: rect.height,
            font: style.font,
            color: style.color,
            background: style.backgroundColor,
            padding: style.padding,
            gap: style.gap,
            display: style.display,
            lineHeight: style.lineHeight,
          },
        ];
      }),
    );
  }, visualSelectors(reference));
}

async function captureSections(page, destination, { reference, width }) {
  for (const section of ['instructions', 'capabilities', 'network']) {
    const selector = '#' + (reference ? 'profile-' : 'agent-') + section;
    const clip = await page.locator(selector).boundingBox();
    if (!clip) {
      throw new Error('Missing visual comparison section: ' + selector);
    }
    await page.screenshot({
      path: new URL(
        (reference ? 'reference-' : 'app-') + section + '-' + width + '.jpg',
        destination,
      ).pathname,
      fullPage: true,
      clip,
      type: 'jpeg',
      quality: 70,
      animations: 'disabled',
    });
  }
}

async function captureVisuals(page, { name, reference, expanded, width }, manifest) {
  if (expanded) {
    await openDisclosures(page, reference);
  }
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => window.scrollTo(0, 0));
  const destination = reference ? referenceOutput : output;
  await page.screenshot({
    path: new URL(name + '-' + width + '.png', destination).pathname,
    fullPage: true,
    animations: 'disabled',
  });
  await page.screenshot({
    path: new URL(name + '-' + width + '.jpg', destination).pathname,
    type: 'jpeg',
    quality: 55,
    animations: 'disabled',
  });
  const metrics = await measureVisuals(page, reference);
  if (expanded) {
    await captureSections(page, destination, { reference, width });
  }
  manifest.push({
    metrics,
    file: (reference ? '../reference/' : '') + name + '-' + width + '.png',
    width,
    height: 1000,
    reference,
    expanded,
  });
}

const host = await releaseHost();
let browser;
const manifest = [];
try {
  browser = await launchBrowser();
  for (const width of [1440, 768, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 1000 } });
    await installFixture(page);
    await page.route('**/api/agents**', (route) => {
      const u = new URL(route.request().url());
      return route.fulfill({
        json:
          u.pathname === '/api/agents'
            ? { agents: profiles.map((p) => p.summary) }
            : profiles.find((p) => p.summary.id === u.pathname.split('/').at(-1)),
      });
    });
    await page.route('**/.scratch/agent-profiles/prototype.html*', (route) =>
      route.fulfill({ contentType: 'text/html', body: html }),
    );
    await page.route('**/web/node_modules/@fontsource-variable/**', async (route) =>
      route.fulfill({
        contentType: 'font/woff2',
        body: await readFile(ROOT + new URL(route.request().url()).pathname.slice(1)),
      }),
    );
    const capture = (name, reference, expanded = false) =>
      captureVisuals(page, { name, reference, expanded, width }, manifest);
    await page.goto(host.origin + '/.scratch/agent-profiles/prototype.html?variant=B');
    await capture('reference-directory', true);
    await page.goto(host.origin + '/agents');
    await page.getByRole('heading', { name: 'Atlas', exact: true }).waitFor();
    await capture('app-directory', false);
    await page.goto(host.origin + '/.scratch/agent-profiles/prototype.html?variant=B&agent=atlas');
    await capture('reference-profile', true);
    await capture('reference-expanded', true, true);
    await page.goto(host.origin + '/agents/' + profiles[0].summary.id);
    await page.getByRole('heading', { name: 'Atlas', exact: true }).waitFor();
    await capture('app-profile', false);
    await capture('app-expanded', false, true);
    await page.close();
    console.log('Captured matching content at ' + width);
  }
  await writeFile(
    new URL('manifest.json', output),
    JSON.stringify(
      {
        phase,
        source_revision: execFileSync('git', ['rev-parse', 'HEAD'], {
          cwd: ROOT,
          encoding: 'utf8',
        }).trim(),
        working_tree_dirty: Boolean(
          execFileSync('git', ['status', '--porcelain'], { cwd: ROOT, encoding: 'utf8' }).trim(),
        ),
        source: 'selected Profile B; prototype data mapped to API fixture',
        images: manifest,
      },
      null,
      2,
    ) + '\n',
  );
} finally {
  await browser?.close();
  await host.stop();
}
