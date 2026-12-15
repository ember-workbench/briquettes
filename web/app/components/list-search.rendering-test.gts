import Service from '@ember/service';
import { render } from '@ember/test-helpers';
import { InputHarness } from '@ember-joinery/test-support';
import { createQuery, role } from '@harnessed-ts/core';
import { ember } from '@harnessed-ts/ember';
import { setupRenderingTest } from 'ember-qunit';
import { module, test } from 'qunit';
import { work } from '../../tests/workspace-fixture.mjs';
import { ConversationIndex } from './conversation-pages';
import { WorkPage } from './work-pages';

class ListReads extends Service {
  conversations() {
    return {
      data: {
        pages: [
          {
            items: [
              { id: 'owner-1', name: 'Worker recovery', role: 'foreman' },
              { id: 'owner-2', name: 'Release planning', role: 'foreman' },
            ],
          },
        ],
      },
    };
  }

  work() {
    return {
      data: {
        items: [
          work,
          {
            ...work,
            id: 'work-2',
            title: 'Plan the release',
            repository: { ...work.repository, name: 'deployment-tools' },
            foreman: { ...work.foreman, session_id: 'owner-2' },
          },
        ],
      },
    };
  }
}

module('List search | Joinery InputHarness', function (hooks) {
  setupRenderingTest(hooks);
  hooks.beforeEach(function () {
    this.owner.register('service:reads', ListReads);
  });

  test('filters conversations by name and restores them when cleared', async function (assert) {
    await render(<template><ConversationIndex /></template>);

    const search = new InputHarness('conversation-search');
    const env = ember();
    const recovery = createQuery(env, [], role('link', { name: /Worker recovery/ }));
    const release = createQuery(env, [], role('link', { name: /Release planning/ }));
    const empty = createQuery(env, [], role('heading', { name: 'No matching conversations' }));

    assert.strictEqual(search.label, 'Search conversations');
    await search.fillIn('RECOVERY');
    assert.strictEqual(await recovery.count(), 1);
    assert.true(await release.isAbsent());

    await search.fillIn('unlisted');
    assert.true(await recovery.isAbsent());
    assert.strictEqual(await empty.count(), 1);

    await search.clear();
    assert.strictEqual(await recovery.count(), 1);
    assert.strictEqual(await release.count(), 1);
    assert.true(await empty.isAbsent());
  });

  test('filters work by title or repository and restores it when cleared', async function (assert) {
    await render(<template><WorkPage /></template>);

    const search = new InputHarness('work-search');
    const env = ember();
    const recovery = createQuery(env, [], role('heading', { name: 'Fix worker recovery' }));
    const release = createQuery(env, [], role('heading', { name: 'Plan the release' }));
    const empty = createQuery(env, [], role('heading', { name: 'No matching work' }));

    assert.strictEqual(search.label, 'Search work items');
    await search.fillIn('Recovery');
    assert.strictEqual(await recovery.count(), 1);
    assert.true(await release.isAbsent());

    await search.fillIn('DEPLOYMENT-TOOLS');
    assert.true(await recovery.isAbsent());
    assert.strictEqual(await release.count(), 1);

    await search.fillIn('unlisted');
    assert.true(await release.isAbsent());
    assert.strictEqual(await empty.count(), 1);

    await search.clear();
    assert.strictEqual(await recovery.count(), 1);
    assert.strictEqual(await release.count(), 1);
    assert.true(await empty.isAbsent());
  });
});
