import Service from '@ember/service';
import { render, rerender } from '@ember/test-helpers';
import { FormHarness, InputHarness, SelectHarness } from '@ember-formwright/test-support';
import { tracked } from '@glimmer/tracking';
import { setupRenderingTest } from 'ember-qunit';
import { module, test } from 'qunit';
import NewWorkItem from './new-work-item';

const repository = {
  id: 'first',
  name: 'First',
  team_id: 'delivery',
  available: true,
  archived: false,
  sandbox_template: { archived: false },
};

class Catalogue extends Service {
  @tracked data = { repositories: [repository] };

  repositories() {
    return this;
  }

  teams() {
    return { data: { teams: [{ id: 'delivery', archived: false, feedback: [] }] } };
  }
}

module('New work item | Formwright', function (hooks) {
  setupRenderingTest(hooks);

  test('a catalogue refresh keeps the selected repository and draft', async function (assert) {
    this.owner.register('service:reads', Catalogue);
    const catalogue = this.owner.lookup('service:reads') as Catalogue;
    await render(<template><NewWorkItem /></template>);

    const form = new FormHarness('new-work-item');
    const choice = form.field('repository', SelectHarness);
    const title = form.field('title', InputHarness);
    assert.strictEqual(choice.value, 'first');
    await title.fillIn('Keep this draft');
    const second = { ...repository, id: 'second', name: 'Second' };
    catalogue.data = { repositories: [second, repository] };
    await rerender();
    assert.strictEqual(choice.value, 'first');
    await choice.select('second');
    catalogue.data = { repositories: [repository, second] };
    await rerender();
    assert.strictEqual(choice.value, 'second');
    assert.strictEqual(title.value, 'Keep this draft');
  });
});
