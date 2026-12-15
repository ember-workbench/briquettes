import { module, test } from 'qunit';
import { setupRenderingTest } from 'ember-qunit';
import { render, rerender } from '@ember/test-helpers';
import { tracked } from '@glimmer/tracking';
import { ember } from '@harnessed-ts/ember';
import { ButtonHarness } from '@ember-joinery/test-support';
import Composer from './composer';
import { ComposerHarness } from './composer.harness';

module('Composer | Ember + Harnessed', function (hooks) {
  setupRenderingTest(hooks);
  hooks.beforeEach(() => localStorage.clear());
  hooks.afterEach(() => localStorage.clear());

  test('same-mounted recovery protects a newer draft and permits repeated Edit attempts', async function (assert) {
    class State {
      @tracked recovery?: { messageID: string; text: string };
      recovered = 0;
      sent: string[] = [];
      send = async (text: string) => {
        this.sent.push(text);
      };
      restored = () => {
        this.recovered++;
      };
    }
    const state = new State();
    await render(
      <template>
        <Composer
          @contextId='rendering-recovery'
          @send={{state.send}}
          @disabled={{false}}
          @recovery={{state.recovery}}
          @recovered={{state.restored}}
        />
      </template>,
    );
    const composer = new ComposerHarness(ember());
    await composer.write('original');
    const button = new ButtonHarness('send-message');
    assert.false(button.isDisabled, 'Joinery harness observes send enabled');
    await button.click();
    assert.deepEqual(state.sent, ['original']);
    await composer.write('newer draft');
    state.recovery = { messageID: 'same-delivery', text: 'original' };
    await rerender();
    assert.strictEqual(await composer.draft(), 'newer draft');
    assert.strictEqual(state.recovered, 0);
    await composer.write('');
    state.recovery = { messageID: 'same-delivery', text: 'original' };
    await rerender();
    assert.strictEqual(await composer.draft(), 'original');
    assert.strictEqual(state.recovered, 1);
    await button.click();
    state.recovery = { messageID: 'same-delivery', text: 'rejected again' };
    await rerender();
    assert.strictEqual(await composer.draft(), 'rejected again');
    assert.strictEqual(state.recovered, 2);
  });
});
