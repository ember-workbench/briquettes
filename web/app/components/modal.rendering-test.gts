import { module, test } from 'qunit';
import { setupRenderingTest } from 'ember-qunit';
import { render } from '@ember/test-helpers';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { DialogHarness, ButtonHarness } from '@ember-joinery/test-support';
import { Modal, Button } from './ui';

module('Controlled workspace dialogs | Joinery harness', function (hooks) {
  setupRenderingTest(hooks);
  test('controlled dialog announces its name, dismisses, and restores opener focus', async function (assert) {
    class State {
      @tracked open = false;
      show = () => {
        this.open = true;
      };
      change = (open: boolean) => {
        this.open = open;
      };
    }
    const state = new State();
    await render(
      <template>
        <Button @name='open-modal' {{on 'click' state.show}}>Open team</Button>
        <Modal
          @open={{state.open}}
          @change={{state.change}}
          @title='Connected team'
          @description='Available specialists'
        >
          <p>Foreman and implementation</p>
        </Modal>
      </template>,
    );
    const opener = new ButtonHarness('open-modal');
    const dialog = new DialogHarness();
    await opener.click();
    assert.true(dialog.isOpen);
    assert.true(dialog.isModal);
    assert.true(dialog.isInTopLayer);
    assert.strictEqual(dialog.label, 'Connected team');
    assert.strictEqual(dialog.descriptionText, 'Available specialists');
    assert.true(dialog.hasFocus);
    await dialog.pressEscape();
    assert.false(state.open);
    assert.true(opener.isFocused);
    await opener.click();
    await dialog.close();
    assert.false(dialog.isOpen);
    assert.true(opener.isFocused);
    await opener.click();
    await dialog.pressOutside();
    assert.false(state.open);
  });
});
