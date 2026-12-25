import { module, test } from 'qunit';
import { setupRenderingTest } from 'ember-qunit';
import { fillIn, render, waitUntil, settled, find, triggerKeyEvent } from '@ember/test-helpers';
import { tracked } from '@glimmer/tracking';
import { ember } from '@harnessed-ts/ember';
import { ButtonHarness, DialogHarness } from '@ember-joinery/test-support';
import WorkItemStatusControl from './work-item-status-control';
import { WorkItemStatusControlHarness } from './work-item-status-control.harness';
import { WorkStatus } from '../status';

module('Work item status | Ember + Harnessed', function (hooks) {
  setupRenderingTest(hooks);

  test('both choices use the dialog, Escape restores focus, and dismissal does not submit', async function (assert) {
    const sent: [WorkStatus, string][] = [];
    const submit = async (status: WorkStatus, summary: string) => {
      sent.push([status, summary]);
    };
    await render(
      <template>
        <WorkItemStatusControl
          @title='Check the release'
          @status={{WorkStatus.Open}}
          @submit={{submit}}
        />
      </template>,
    );
    const control = new WorkItemStatusControlHarness(ember());
    const dialog = new DialogHarness();
    const opener = new ButtonHarness('work-item-status');
    await control.open();
    await control.choose('Completed');
    assert.strictEqual(dialog.label, 'Complete this work item?');
    assert.true(dialog.descriptionText.includes('Agents can still have active work.'));
    assert.true(dialog.descriptionText.includes('schedule sandbox deletion'));
    assert.true(
      document.querySelector('[role=dialog]')?.textContent?.includes('Check the release'),
    );
    assert.strictEqual(
      document.querySelector('[role=dialog] label')?.textContent?.trim(),
      'Completion summary (optional)',
    );
    await dialog.pressEscape();
    await waitUntil(() => opener.isFocused);
    assert.notOk(dialog.isOpen);
    assert.deepEqual(sent, []);

    await control.open();
    await control.choose('Canceled');
    assert.strictEqual(dialog.label, 'Cancel this work item?');
    assert.true(dialog.descriptionText.includes('stop queued work'));
    assert.true(document.querySelector('[role=dialog]')?.textContent?.includes('best effort'));
    assert.strictEqual(
      document.querySelector('[role=dialog] label')?.textContent?.trim(),
      'Cancellation message (optional)',
    );
    await new ButtonHarness('confirm-closure').click();
    assert.deepEqual(sent, [[WorkStatus.Canceled, '']]);
  });

  test('choosing the current status closes the menu without submitting', async function (assert) {
    let submissions = 0;
    const submit = async () => {
      submissions++;
    };
    await render(
      <template>
        <WorkItemStatusControl
          @title='Check the release'
          @status={{WorkStatus.Open}}
          @submit={{submit}}
        />
      </template>,
    );
    const control = new WorkItemStatusControlHarness(ember());
    const opener = new ButtonHarness('work-item-status');
    await control.open();
    assert.strictEqual(await control.option('Open').attribute('aria-current'), 'true');
    await control.choose('Open');
    assert.strictEqual(await control.trigger().attribute('aria-expanded'), 'false');
    assert.true(opener.isFocused);
    assert.notOk(new DialogHarness().isOpen);
    assert.strictEqual(submissions, 0);
  });

  test('opening without pointer focus still closes when focus leaves', async function (assert) {
    const submit = async () => {};
    await render(
      <template>
        <button type='button' data-testid='outside'>Outside</button>
        <WorkItemStatusControl
          @title='Check the release'
          @status={{WorkStatus.Open}}
          @submit={{submit}}
        />
      </template>,
    );
    const outside = find('[data-testid="outside"]') as HTMLButtonElement;
    const trigger = find('[data-testid="work-item-status"]') as HTMLButtonElement;
    outside.focus();
    trigger.click();
    await settled();
    assert.strictEqual(document.activeElement, trigger);
    assert.strictEqual(trigger.getAttribute('aria-expanded'), 'true');
    outside.focus();
    await settled();
    assert.strictEqual(trigger.getAttribute('aria-expanded'), 'false');
  });

  test('sends a completion summary once and disables dismissal while pending', async function (assert) {
    const sent: [WorkStatus, string][] = [];
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    const submit = (status: WorkStatus, summary: string) => {
      sent.push([status, summary]);
      return pending;
    };
    await render(
      <template>
        <WorkItemStatusControl
          @title='Check the release'
          @status={{WorkStatus.Open}}
          @submit={{submit}}
        />
      </template>,
    );
    const control = new WorkItemStatusControlHarness(ember());
    await control.open();
    await control.choose('Completed');
    await fillIn('[role="dialog"] textarea', 'Release checks passed');
    const confirm = new ButtonHarness('confirm-closure');
    const close = document.querySelector<HTMLButtonElement>('[aria-label="Close dialog"]');
    try {
      await confirm.click();
      assert.true(close?.disabled);
      close?.click();
      await triggerKeyEvent('[role="dialog"]', 'keydown', 'Escape');
      assert.true(new DialogHarness().isOpen);
      assert.strictEqual(
        document.querySelector('[role="dialog"] [role="status"]')?.textContent?.trim(),
        'Requesting closure…',
      );
      document.querySelector<HTMLButtonElement>('[role="dialog"] .primary')?.click();
      assert.deepEqual(sent, [[WorkStatus.Completed, 'Release checks passed']]);
    } finally {
      release();
    }
    await waitUntil(() => !new DialogHarness().isOpen);
  });

  test('terminal status is read-only and keeps the size of the Open control', async function (assert) {
    class State {
      @tracked status: WorkStatus = WorkStatus.Open;
    }
    const state = new State();
    const submit = async () => {};
    await render(
      <template>
        <WorkItemStatusControl
          @title='Check the release'
          @status={{state.status}}
          @submit={{submit}}
        />
      </template>,
    );
    const control = new WorkItemStatusControlHarness(ember());
    const { width, height } = await control.size();
    for (const status of [WorkStatus.Completed, WorkStatus.Canceled]) {
      state.status = status;
      await settled();
      const terminal = await control.size();
      assert.strictEqual(terminal.width, width);
      assert.strictEqual(terminal.height, height);
      assert.strictEqual(
        find('[data-testid="work-item-status"]')?.textContent?.trim(),
        status.label,
      );
      assert.strictEqual(find('[data-testid="work-item-status"]')?.tagName, 'SPAN');
    }
  });
});
