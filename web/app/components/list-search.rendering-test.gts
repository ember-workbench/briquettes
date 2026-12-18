import Service from '@ember/service';
import { render } from '@ember/test-helpers';
import { InputHarness } from '@ember-joinery/test-support';
import { createQuery, role } from '@harnessed-ts/core';
import { ember } from '@harnessed-ts/ember';
import { setupRenderingTest } from 'ember-qunit';
import { module, test } from 'qunit';
import { work } from '../../tests/workspace-fixture.mjs';
import { WorkPage } from './work-pages';

class ListReads extends Service {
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
