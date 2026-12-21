import assert from 'node:assert/strict';
import { mkdir } from 'node:fs/promises';
import { releaseHost } from './release-host.mjs';
import { launchBrowser } from './browser-runtime.mjs';
import { installFixture } from './workspace-fixture.mjs';

const teamID = '11111111-1111-4111-8111-111111111111';
const agents = [
  ['22222222-2222-4222-8222-222222222222', 'coordinator', 'Coordinates delivery.'],
  ['33333333-3333-4333-8333-333333333333', 'spec', 'Clarifies requirements.'],
  ['44444444-4444-4444-8444-444444444444', 'implement', 'Makes and verifies changes.'],
].map(([id, name, description]) => ({
  id,
  name,
  description,
  archived: false,
  readiness: 'ready',
  harness: 'codex',
  provider: 'OpenAI',
  model: 'Example model',
}));

const output = new URL('../test-results/team-configuration/', import.meta.url);
await mkdir(output, { recursive: true });
const host = await releaseHost();
const browser = await launchBrowser();
try {
  for (const width of [1440, 390]) {
    const context = await browser.newContext({ viewport: { width, height: 1000 } });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await installFixture(page);
    let team;
    let repository = {
      id: '101',
      name: 'example/project',
      url: 'https://github.com/example/project.git',
      default_branch: 'main',
      archived: false,
      available: true,
      assignment_version: 1,
    };
    const detail = () => ({
      ...team,
      members: [team.foreman_id, ...team.expert_ids].map((id) =>
        agents.find((agent) => agent.id === id),
      ),
      feedback: [],
      repository_count: repository.team_id === teamID ? 1 : 0,
    });
    await page.route('**/api/agents*', (route) => route.fulfill({ json: { agents } }));
    await page.route('**/api/teams**', async (route) => {
      const request = route.request();
      const path = new URL(request.url()).pathname;
      if (request.method() === 'POST') {
        team = {
          ...request.postDataJSON(),
          id: teamID,
          version: 1,
          expert_ids: [],
          archived: false,
        };
        return route.fulfill({ status: 201, json: detail() });
      }
      if (request.method() === 'PUT') {
        assert.equal(request.headers()['if-match'], '"' + team.version + '"');
        team = { ...team, ...request.postDataJSON(), version: team.version + 1 };
        return route.fulfill({ json: detail() });
      }
      return route.fulfill({
        json: path === '/api/teams' ? { teams: team ? [detail()] : [] } : detail(),
      });
    });
    await page.route('**/api/repositories**', (route) => {
      const request = route.request();
      if (request.method() === 'PUT') {
        assert.equal(request.headers()['if-match'], '"' + repository.assignment_version + '"');
        const team = request.postDataJSON().team_id;
        repository = {
          ...repository,
          team_id: team,
          team_name: team ? 'Repository delivery' : undefined,
          assignment_version: repository.assignment_version + 1,
        };
        return route.fulfill({ json: repository });
      }
      return route.fulfill({ json: { repositories: [repository] } });
    });
    const capture = async (name) => {
      await page.evaluate(() => document.fonts.ready);
      await page.screenshot({
        path: new URL(name + '-' + width + '.png', output).pathname,
        fullPage: true,
        animations: 'disabled',
      });
      assert(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        'no horizontal page overflow',
      );
    };
    await page.goto(host.origin + '/teams');
    await page.getByRole('button', { name: 'New team' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Name', { exact: true }).fill('Repository delivery');
    await dialog
      .getByLabel('Description')
      .fill('Specification and implementation for repository work.');
    await dialog.getByLabel('Foreman').selectOption(agents[0].id);
    await dialog.getByRole('button', { name: 'Create team' }).click();
    await page.waitForURL('**/teams/' + teamID);
    await page.getByRole('button', { name: 'Add Agent' }).click();
    await dialog.getByRole('button', { name: 'spec', exact: true }).click();
    await page.getByRole('button', { name: 'Make Foreman' }).waitFor();
    await page.getByRole('button', { name: 'Add Agent' }).click();
    await dialog.getByRole('button', { name: 'implement', exact: true }).click();
    await page.getByRole('heading', { name: 'Implement', exact: true }).waitFor();
    await capture('team');
    assert.equal(await page.locator('.team-foreman').count(), 1);
    await page
      .locator('.team-member')
      .filter({ hasText: 'Spec' })
      .getByRole('button', { name: 'Make Foreman' })
      .click();
    await page.locator('.team-foreman').getByRole('heading', { name: 'Spec Foreman' }).waitFor();
    await page.getByRole('button', { name: 'Add Agent' }).and(page.locator(':focus')).waitFor();
    await page.getByRole('link', { name: '0 repositories' }).click();
    await page.waitForURL('**/repositories?team=' + teamID);
    await page.getByRole('combobox', { name: 'Filter by team' }).selectOption('');
    await page
      .getByRole('combobox', { name: 'Agent team for example/project' })
      .selectOption(teamID);
    await page.waitForResponse(
      (response) =>
        response.url().includes('/api/repositories') && response.request().method() === 'GET',
    );
    await capture('repositories');
    await page.goto(host.origin + '/teams');
    await page.getByRole('link', { name: 'Repository delivery' }).waitFor();
    await capture('teams');
    assert.equal(errors.length, 0, errors.join('\n'));
    await context.close();
  }
  console.log('PASS team configuration and repository assignments at 1440px and 390px');
} finally {
  await browser.close();
  await host.stop();
}
