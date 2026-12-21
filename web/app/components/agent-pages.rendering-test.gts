import { render } from '@ember/test-helpers';
import Service from '@ember/service';
import { CollapsibleHarness, InputHarness, ToggleGroupHarness } from '@ember-joinery/test-support';
import { setupRenderingTest } from 'ember-qunit';
import { module, test } from 'qunit';
import { agentProfile } from '../../tests/agent-fixture.mjs';
import { ProfileDocument, AgentDirectory } from './agent-pages';
import type { components } from '../api/schema';

module('Agent profile | Joinery disclosures', function (hooks) {
  setupRenderingTest(hooks);
  test('supporting prompts expose sanitized Markdown and preserve accessible disclosure state', async function (assert) {
    const profile = structuredClone(agentProfile) as components['schemas']['AgentProfile'];
    profile.instructions.body +=
      '\n\n<script>alert("unsafe")</script> [Unsafe](javascript:alert(1))';
    await render(<template><ProfileDocument @profile={{profile}} /></template>);
    const source = new CollapsibleHarness('research-handbook');
    assert.false(source.isOpen);
    assert.true(source.controlsContent);
    assert.strictEqual(source.text, '');
    await source.open();
    assert.true(source.isShown);
    assert.true(source.text.includes('Evidence standards'));
    assert.strictEqual(
      document.querySelectorAll('.agent-reader script, .agent-reader a[href^="javascript:"]')
        .length,
      0,
    );
    const runtime = document.querySelector('.agent-runtime-card');
    assert.true(runtime!.textContent!.includes('codex'));
    assert.true(runtime!.textContent!.includes('OpenAI'));
    assert.true(runtime!.textContent!.includes('GPT Research'));
    const tools = new CollapsibleHarness('workspace-tools');
    assert.true(tools.isOpen);
    await tools.close();
    assert.false(tools.isShown);
    await tools.open();
    assert.true(tools.controlsContent);
    assert.true(tools.text.includes('Approval required'));
    assert.true(tools.text.includes('pending_tool'));
    assert.true(tools.text.includes('Tool details unavailable'));
    const unrestricted = new CollapsibleHarness('research-tools');
    await unrestricted.open();
    assert.true(unrestricted.text.includes('All current and future tools'));
    assert.true(unrestricted.text.includes('Server discovery unavailable'));
    const policy = new CollapsibleHarness('documentation');
    await policy.open();
    assert.true(policy.controlsContent);
    assert.true(policy.text.includes('https://docs.example.com'));
    assert.true(policy.text.includes('Authorization'));
    const unresolved = new CollapsibleHarness('documentation-mirror');
    await unresolved.open();
    assert.true(unresolved.text.includes('Policy details unavailable'));
    await source.close();
    assert.false(source.isShown);
  });
});

class DirectoryReads extends Service {
  agents() {
    return {
      data: {
        agents: [
          agentProfile.summary,
          { ...agentProfile.summary, id: '22222222-2222-4222-8222-222222222222', archived: true },
        ],
      },
    };
  }
}
module('Agent directory | Joinery controls', function (hooks) {
  setupRenderingTest(hooks);
  hooks.beforeEach(function () {
    this.owner.register('service:reads', DirectoryReads);
  });
  test('searches agent information and includes archived identities on request', async function (assert) {
    await render(<template><AgentDirectory /></template>);
    const search = new InputHarness('agent-search');
    const filter = new ToggleGroupHarness('agent-filter');
    assert.strictEqual(document.querySelectorAll('.agent-card').length, 1);
    await filter.toggle('archived');
    assert.true(filter.isPressed('archived'));
    assert.strictEqual(document.querySelectorAll('.agent-card').length, 1);
    assert.true(document.querySelector('.agent-card')!.textContent!.includes('Archived'));
    for (const name of ['Atlas Research', 'atlas-research']) {
      await search.fillIn(name);
      assert.strictEqual(document.querySelectorAll('.agent-card').length, 1, name);
    }
    await search.fillIn('OPENAI');
    assert.strictEqual(document.querySelectorAll('.agent-card').length, 1);
    await search.fillIn('not present');
    assert.strictEqual(document.querySelectorAll('.agent-card').length, 0);
    await search.clear();
    await filter.toggle('active');
    assert.true(filter.isPressed('active'));
    assert.strictEqual(document.querySelectorAll('.agent-card').length, 1);
  });
});
