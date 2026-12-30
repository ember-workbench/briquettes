import assert from 'node:assert/strict';
import { mkdir } from 'node:fs/promises';
import { test } from './release-browser-test.mjs';
import { installFixture } from './workspace-fixture.mjs';
import { agentProfile } from './agent-fixture.mjs';

const sandboxTemplate = {
  id: '77777777-7777-4777-8777-777777777777',
  name: 'go-development',
  readiness: 'ready',
  archived: false,
};
const teamID = '11111111-1111-4111-8111-111111111111';
const agents = [
  ['22222222-2222-4222-8222-222222222222', 'coordinator', 'Coordinates delivery.'],
  ['33333333-3333-4333-8333-333333333333', 'spec', 'Clarifies requirements.'],
  ['44444444-4444-4444-8444-444444444444', 'implement', 'Makes and verifies changes.'],
  ['55555555-5555-4555-8555-555555555555', 'platform', 'Manages the platform and deployment.'],
  ['66666666-6666-4666-8666-666666666666', 'review', 'Reviews changes and reports findings.'],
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

async function installTeamAgentRoutes(page) {
  await page.route('**/api/agents**', (route) => {
    const path = new URL(route.request().url()).pathname;
    return route.fulfill({
      json:
        path === '/api/agents'
          ? { agents }
          : { ...agentProfile, summary: agents.find((agent) => path.endsWith(agent.id)) },
    });
  });
}

async function installRepositoryRoutes(page) {
  let repository = {
    id: '101',
    name: 'example/project',
    url: 'https://github.com/example/project.git',
    default_branch: 'main',
    archived: false,
    available: true,
    assignment_version: 1,
  };
  const archivedRepository = {
    ...repository,
    id: '102',
    name: 'example/archived-project',
    archived: true,
  };
  await page.route('**/api/sandbox-templates**', (route) =>
    route.fulfill({ json: { sandbox_templates: [sandboxTemplate] } }),
  );
  await page.route('**/api/repositories**', (route) => {
    const request = route.request();
    if (request.method() === 'PUT') {
      assert.equal(request.headers()['if-match'], '"' + repository.assignment_version + '"');
      const { team_id: team, sandbox_template_id: template } = request.postDataJSON();
      repository = {
        ...repository,
        team_id: team,
        team_name: team ? 'Repository delivery' : undefined,
        sandbox_template: template ? sandboxTemplate : undefined,
        assignment_version: repository.assignment_version + 1,
      };
      return route.fulfill({ json: repository });
    }
    return route.fulfill({ json: { repositories: [repository, archivedRepository] } });
  });
  return () => repository;
}

async function installTeamRoutes(page, readRepository) {
  let team;
  const detail = () => ({
    ...team,
    members: [team.foreman_id, ...team.expert_ids].map((id) =>
      agents.find((agent) => agent.id === id),
    ),
    feedback: [],
    repository_count: readRepository().team_id === teamID ? 1 : 0,
  });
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
}

function captureTeamPage(page, output, width) {
  return async (name, fullPage = true) => {
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({
      path: new URL(name + '-' + width + '.png', output).pathname,
      fullPage,
      animations: 'disabled',
    });
    assert(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      'no horizontal page overflow',
    );
  };
}

async function backLinkPosition(page, name) {
  const link = page.getByRole('link', { name, exact: true });
  await link.waitFor();
  const { x, y, height } = await link.boundingBox();
  return { x, y, height };
}

async function createTeam(page, capture, workItemBack) {
  await page.getByRole('button', { name: 'New team' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Create team' }).click();
  await dialog.getByText('Enter a team name.', { exact: true }).waitFor();
  await dialog.getByText('Select a Foreman.', { exact: true }).waitFor();
  await capture('new-team-error', false);
  await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Repository delivery');
  await dialog
    .getByRole('textbox', { name: 'Description' })
    .fill('Specification and implementation for repository work.');
  await dialog.getByRole('combobox', { name: 'Foreman' }).selectOption(agents[0].id);
  await dialog.getByRole('button', { name: 'Create team' }).click();
  await page.waitForURL('**/teams/' + teamID);
  assert.deepEqual(
    await backLinkPosition(page, 'All teams'),
    workItemBack,
    'team back link aligns',
  );
}

async function editTeam(page, capture) {
  const dialog = page.getByRole('dialog');
  await page.getByRole('button', { name: 'Edit details' }).click();
  await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('');
  await dialog.getByRole('button', { name: 'Save details' }).click();
  await dialog.getByText('Enter a team name.', { exact: true }).waitFor();
  await capture('edit-team-error', false);
  await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Repository delivery');
  await dialog.getByRole('button', { name: 'Save details' }).click();
  await dialog.waitFor({ state: 'hidden' });
}

async function addAndReplaceAgents(page, capture) {
  const dialog = page.getByRole('dialog');
  await page.getByRole('button', { name: 'Add Agent' }).click();
  await dialog.getByRole('button', { name: 'Spec', exact: true }).waitFor();
  const searchBox = await dialog.locator('.directory-search').boundingBox();
  const resultsBox = await dialog.locator('.team-picker-results').boundingBox();
  assert.equal(searchBox.width, resultsBox.width, 'search and Agent results align');
  await capture('add-agent', false);
  await dialog.getByRole('textbox', { name: 'Search Agents' }).fill('Clarifies');
  assert.equal(await dialog.locator('.team-agent-option').count(), 1);
  await dialog.getByRole('button', { name: 'Spec', exact: true }).click();
  await page.getByRole('button', { name: 'Make Foreman' }).waitFor();
  await page.getByRole('button', { name: 'Add Agent' }).click();
  await dialog.getByRole('button', { name: 'Implement', exact: true }).click();
  await page.getByRole('heading', { name: 'Implement', exact: true }).waitFor();
  const replaceImplement = page
    .locator('.team-member')
    .filter({ hasText: 'Implement' })
    .getByRole('button', { name: 'Replace Agent' });
  await replaceImplement.click();
  await dialog.getByRole('button', { name: 'Review', exact: true }).waitFor();
  await capture('replace-agent', false);
  await page.keyboard.press('Escape');
  await dialog.waitFor({ state: 'hidden' });
  await replaceImplement.and(page.locator(':focus')).waitFor();
  await capture('team');
  assert.equal(await page.locator('.team-foreman').count(), 1);
}

async function checkForemanProfile(page, workItemBack) {
  await page
    .locator('.team-member')
    .filter({ hasText: 'Spec' })
    .getByRole('button', { name: 'Make Foreman' })
    .click();
  await page.locator('.team-foreman').getByRole('heading', { name: 'Spec Foreman' }).waitFor();
  await page.getByRole('button', { name: 'Add Agent' }).and(page.locator(':focus')).waitFor();
  await page.locator('.team-foreman').getByRole('link', { name: 'View Agent profile' }).click();
  await page.waitForURL('**/agents/' + agents[1].id);
  await page.getByRole('heading', { name: 'Spec', exact: true }).waitFor();
  assert.deepEqual(
    await backLinkPosition(page, 'All agents'),
    workItemBack,
    'Agent back link aligns',
  );
  assert.equal(page.context().pages().length, 1, 'Agent profile opens in the same tab');
  await page.goBack();
}

async function assignRepository(page, readRepository, width) {
  await page.getByRole('link', { name: '0 repositories' }).click();
  await page.waitForURL('**/repositories?team=' + teamID);
  await page.getByRole('combobox', { name: 'Filter by team' }).selectOption('');
  await page.getByRole('combobox', { name: 'Agent team for example/project' }).selectOption(teamID);
  await page.waitForResponse(
    (response) =>
      response.url().includes('/api/repositories') && response.request().method() === 'GET',
  );
  await page
    .getByRole('combobox', { name: 'Sandbox template for example/project' })
    .selectOption(sandboxTemplate.id);
  await page.waitForResponse(
    (r) => r.url().includes('/api/repositories') && r.request().method() === 'GET',
  );
  const repository = readRepository();
  assert.equal(repository.team_id, teamID);
  assert.equal(repository.sandbox_template.id, sandboxTemplate.id);
  if (width === 1440) {
    await checkAssignmentAlignment(page);
  }
}

async function checkAssignmentAlignment(page) {
  const teamBox = await page
    .getByRole('combobox', { name: 'Agent team for example/project' })
    .boundingBox();
  const sandboxBox = await page
    .getByRole('combobox', { name: 'Sandbox template for example/project' })
    .boundingBox();
  assert.equal(teamBox.y, sandboxBox.y, 'assignment selectors align');
}

async function checkRepositoryFilters(page, capture) {
  const availabilityFilter = page.getByRole('combobox', { name: 'Filter by availability' });
  const assignmentFilter = page.getByRole('combobox', { name: 'Filter by assignment' });
  await availabilityFilter.selectOption({ label: 'Archived' });
  assert.equal(await page.locator('article.repository-row').count(), 1);
  await page.getByRole('combobox', { name: 'Agent team for example/archived-project' }).waitFor();
  await availabilityFilter.selectOption('');
  await assignmentFilter.selectOption({ label: 'Complete' });
  assert.equal(await page.locator('article.repository-row').count(), 1);
  await page.getByRole('combobox', { name: 'Agent team for example/project' }).waitFor();
  await assignmentFilter.selectOption('');
  await capture('repositories');
}

async function checkArchivedRepository(page, host, repositoryID, capture) {
  await page.route('**/api/work-items', (route) => {
    if (route.request().method() === 'POST') {
      return route.fulfill({
        status: 400,
        json: { message: 'The repository is unavailable or archived.' },
      });
    }
    return route.fallback();
  });
  await page.goto(host.origin + '/work-items/new');
  const repositoryPicker = page.getByRole('combobox', { name: 'Repository' });
  await repositoryPicker
    .getByRole('option', { name: 'example/archived-project (Archived)' })
    .waitFor({ state: 'attached' });
  assert.equal(
    await repositoryPicker
      .getByRole('option', { name: 'example/archived-project (Archived)' })
      .isDisabled(),
    true,
  );
  await repositoryPicker.selectOption(repositoryID);
  await page.getByRole('textbox', { name: 'Title', exact: true }).fill('Check repository access');
  await page
    .getByRole('textbox', { name: 'Description', exact: true })
    .fill('Validate the selected repository.');
  await page.getByRole('button', { name: 'Create work item', exact: true }).click();
  await page.getByRole('alert').getByText('The repository is unavailable or archived.').waitFor();
  assert.equal(
    await page.getByRole('textbox', { name: 'Title', exact: true }).inputValue(),
    'Check repository access',
  );
  assert.equal(await page.locator('.form-errors .fw-error').count(), 1);
  await capture('work-item-error');
}

async function checkTeamConfiguration(browser, host, output, width) {
  const context = await browser.newContext({
    viewport: { width, height: width === 390 ? 844 : 1000 },
  });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await installFixture(page);
  try {
    await installTeamAgentRoutes(page);
    const readRepository = await installRepositoryRoutes(page);
    await installTeamRoutes(page, readRepository);
    const capture = captureTeamPage(page, output, width);
    await page.goto(host.origin + '/work-items/work-1');
    const workItemBack = await backLinkPosition(page, 'All work items');
    await page.goto(host.origin + '/teams');
    await createTeam(page, capture, workItemBack);
    await editTeam(page, capture);
    await addAndReplaceAgents(page, capture);
    await checkForemanProfile(page, workItemBack);
    await assignRepository(page, readRepository, width);
    await checkRepositoryFilters(page, capture);
    await page.goto(host.origin + '/teams');
    await page.getByRole('link', { name: 'Repository delivery' }).waitFor();
    await capture('teams');
    await checkArchivedRepository(page, host, readRepository().id, capture);
    assert.equal(errors.length, 0, errors.join('\n'));
  } finally {
    await context.close();
  }
}

test('Team configuration and repository assignments', async ({ host, browser }) => {
  const output = new URL('../test-results/team-configuration/', import.meta.url);
  await mkdir(output, { recursive: true });
  for (const width of [1440, 390]) {
    await checkTeamConfiguration(browser, host, output, width);
  }
  console.log('PASS team configuration and repository assignments at 1440px and 390px');
});
