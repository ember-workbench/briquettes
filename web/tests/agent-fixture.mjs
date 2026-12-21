import { installFixture } from './workspace-fixture.mjs';
export const AGENT_ID = '11111111-1111-4111-8111-111111111111';
export const ARCHIVED_ID = '22222222-2222-4222-8222-222222222222';
export const agentProfile = {
  summary: {
    id: AGENT_ID,
    name: 'atlas-research',
    description: 'Careful research, clear findings, and a well marked path forward.',
    archived: false,
    readiness: 'ready',
    harness: 'codex',
    provider: 'OpenAI',
    model: 'GPT Research',
  },
  configuration_available: true,
  harness_available: true,
  model_available: true,
  network_policies: [
    {
      name: 'documentation',
      available: true,
      destinations: [
        { origin: 'https://docs.example.com', headers: ['Authorization', 'X-Project'] },
        { origin: 'https://registry.example.com:443', headers: [] },
      ],
    },
    { name: 'documentation-mirror', available: false, destinations: [] },
  ],
  skills: ['documentation-writer', 'engineering-quality', 'diagnosing-bugs'],
  tool_servers: [
    {
      name: 'workspace-tools',
      available: true,
      all_tools: false,
      require_approval: true,
      tools: [
        {
          name: 'read_documentation',
          description: 'Read authoritative documentation for the current project.',
          available: true,
        },
        {
          name: 'inspect_repository',
          description: 'Inspect source files and report findings with locations.',
          available: true,
        },
        { name: 'pending_tool', description: '', available: false },
      ],
    },
    {
      name: 'research-tools',
      available: false,
      all_tools: true,
      require_approval: false,
      tools: [],
    },
  ],
  subagents: [{ alias: 'editor', target: 'technical-editor', mode: 'AsTool', available: false }],
  instructions: {
    body: '# Research with care\n\nStart with **primary sources**. Keep claims connected to evidence.\n\n## Working agreements\n\n- Explain assumptions.\n- Preserve useful context.\n- Return clear findings.\n\n| Source | Purpose |\n| --- | --- |\n| Documentation | Establish the contract |\n| Tests | Verify behavior |',
    library: '',
    key: '',
    available: true,
  },
  prompt_sources: [
    {
      name: 'research-handbook',
      alias: 'handbook',
      available: true,
      entries: [
        {
          body: '## Evidence standards\n\nUse independent observations and record limitations.\n\n> A useful finding is specific enough to verify.',
          key: 'evidence.md',
        },
      ],
    },
  ],
  notices: ['network_access_unconfirmed', 'configuration_warning'],
  previous_revision_prepared: false,
};
export async function installAgentFixture(
  page,
  { state = 'populated', profile = agentProfile } = {},
) {
  await installFixture(page);
  const archived = structuredClone(profile);
  archived.summary.id = ARCHIVED_ID;
  archived.summary.archived = true;
  archived.summary.readiness = 'failed';
  archived.previous_revision_prepared = true;
  const missing = structuredClone(profile.summary);
  Object.assign(missing, {
    id: '33333333-3333-4333-8333-333333333333',
    name: 'lumen',
    description: '',
    model: '',
    readiness: 'unknown',
  });
  await page.route('**/api/agents**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (state === 'loading') return;
    if (state === 'error')
      return route.fulfill({ status: 503, json: { message: 'Catalogue unavailable' } });
    if (path === '/api/agents')
      return route.fulfill({
        json: { agents: state === 'empty' ? [] : [profile.summary, archived.summary, missing] },
      });
    const id = path.split('/').at(-1);
    if (id === AGENT_ID) return route.fulfill({ json: profile });
    if (id === ARCHIVED_ID) return route.fulfill({ json: archived });
    if (id === missing.id)
      return route.fulfill({
        json: {
          ...profile,
          summary: missing,
          configuration_available: false,
          harness_available: false,
          model_available: false,
          notices: [],
          instructions: { body: '', library: '', key: '', available: false },
          prompt_sources: [],
          skills: [],
          tool_servers: [],
          subagents: [],
          network_policies: [],
        },
      });
    return route.fulfill({ status: 404, json: { message: 'Agent not found' } });
  });
}
