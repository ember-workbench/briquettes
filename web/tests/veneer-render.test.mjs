import assert from 'node:assert/strict';
import { existsSync } from 'node:fs';
import { test } from 'node:test';

test('the Ember render entry returns Workspace pages without browser API requests', async (t) => {
  const requests = t.mock.method(globalThis, 'Request');
  const entry = new URL('../dist-ssr/ssr.mjs', import.meta.url);
  assert.ok(existsSync(entry), 'the build emits the Node render entry');
  const { render } = await import(entry.href);
  await checkWorkspaceRoutes(render);
  await checkEmptyCatalogue(render);
  await checkAgentIsolation(render);
  assert.equal(requests.mock.callCount(), 0, 'the server render does not call the browser API');
});

async function checkWorkspaceRoutes(render) {
  const pages = [
    ['/work-items', 'Work in motion'],
    ['/work-items/new', 'New work item'],
    ['/agents', 'Agents'],
    ['/teams', 'Teams'],
    ['/repositories?team=example', 'Repositories'],
  ];
  for (const [url, heading] of pages) {
    const result = await render({ url, headers: {}, props: {} });
    assert.equal(result.status, 200, url);
    assert.ok(result.body.match(/<h1[^>]*>(.*?)<\/h1>/s)?.[1]?.startsWith(heading), url);
    assert.match(result.body, /href="\/work-items\/new"/);
  }
}

async function checkEmptyCatalogue(render) {
  const noRepositories = await render({
    url: '/work-items/new',
    headers: {},
    props: { repositories: { repositories: [] }, teams: { teams: [] } },
  });
  assert.ok(noRepositories.body.includes('No repositories found.'));
}

async function checkAgentIsolation(render) {
  const url = '/agents';
  const populated = await render({
    url,
    headers: {},
    props: {
      agents: {
        agents: [
          { id: 'fixture-agent', name: 'Field Research', readiness: 'ready', archived: false },
        ],
      },
    },
  });
  assert.match(populated.head, /Agents · Briquettes/);
  assert.match(populated.body.replace(/<!--%[^%]*%-->/g, ''), />Field Research<\/a>/);
  const empty = await render({ url, headers: {}, props: { agents: { agents: [] } } });
  assert.doesNotMatch(empty.body, /Field Research/);
}
