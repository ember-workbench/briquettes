import { module, test } from 'qunit';
import { setupRenderingTest } from 'ember-qunit';
import { render, rerender, getRootElement } from '@ember/test-helpers';
import { tracked } from '@glimmer/tracking';
import { MessageScrollerHarness } from '@ember-joinery/test-support';
import Transcript from './transcript';
import type { TaskView } from '../api/client';

function task(index: number): TaskView {
  return {
    id: 'turn-' + index,
    context_id: 'scroller-rendering',
    created_at: new Date(Date.UTC(2026, 0, 1, 0, index + 5)).toISOString(),
    status: 'working',
    entries: [
      {
        id: 'message-' + index,
        role: 'agent',
        kind: 'message',
        text: ('Long transcript ' + index + '. ').repeat(100),
      },
    ],
  };
}

module('Transcript | Joinery MessageScroller', function (hooks) {
  setupRenderingTest(hooks);
  test('labels transcript speakers and groups consecutive agent entries', async function (assert) {
    const entries = [
      { id: 'user', role: 'user', kind: 'message', text: 'Start' },
      { id: 'system', role: 'system', kind: 'message', text: 'Notice' },
      { id: 'agent-message', role: 'agent', kind: 'message', text: 'Reply' },
      { id: 'agent-artifact', role: 'agent', kind: 'artifact', text: 'Result' },
      { id: 'unrecognized', role: 'future-role', kind: 'message', text: 'Unattributed' },
    ];
    const tasks: TaskView[] = [{ ...task(0), status: 'completed', entries }];
    await render(<template><Transcript @tasks={{tasks}} @expertID='spec' @isForeman={{false}} /></template>);

    const articles = [...getRootElement().querySelectorAll('article')];
    assert.deepEqual(
      articles.map((article) => article.getAttribute('aria-label')),
      ['Foreman message', 'System message', 'Spec message', 'Unknown sender message'],
    );
    assert.true(articles[2]?.textContent?.includes('Reply'));
    assert.true(articles[2]?.textContent?.includes('Result'));
    assert.ok(articles[1]?.querySelector('.avatar-system svg'));
    assert.true(articles[3]?.classList.contains('entry-agent'));
  });

  test('streams follow only at the end, preserve upward reading and prepends, and contain focus links', async function (assert) {
    class State {
      @tracked tasks = Array.from({ length: 10 }, (_, i) => task(i));
      @tracked focus?: string;
    }
    const state = new State();
    await render(
      <template>
        {{! The scroll test needs a viewport with a fixed height. }}
        {{! eslint-disable-next-line ember/template-no-inline-styles }}
        <div style='height:480px;display:flex;flex-direction:column'>
          <Transcript @tasks={{state.tasks}} @expertID='lead' @isForeman={{true}} @focusTask={{state.focus}} />
        </div>
      </template>,
    );
    const scroller = new MessageScrollerHarness();
    await scroller.settle();
    assert.true(scroller.isAtEnd, 'opens at end through Joinery');
    state.tasks = [...state.tasks, task(10)];
    await rerender();
    await scroller.settle();
    assert.true(scroller.isAtEnd, 'appended turn follows');
    state.tasks = state.tasks.map((t) =>
      t.id === 'turn-10'
        ? {
            ...t,
            entries: [
              { ...t.entries[0]!, text: t.entries[0]!.text + ' streaming delta '.repeat(100) },
            ],
          }
        : t,
    );
    await rerender();
    await scroller.settle();
    assert.true(scroller.isAtEnd, 'streamed content follows without Briquettes scroll commands');

    await scroller.scrollTo(350);
    const top = scroller.scrollTop;
    state.tasks = [...state.tasks, task(11)];
    await rerender();
    await scroller.settle();
    assert.true(
      Math.abs(scroller.scrollTop - top) < 2,
      'new content does not pull a reader downward',
    );
    assert.true(scroller.canScrollToEnd);
    assert.true(scroller.isButtonActive('end'), 'unread prompt can jump to the latest message');
    await scroller.clickButton();
    assert.true(scroller.isAtEnd);
    assert.strictEqual(scroller.queryPart('button', 'end'), null, 'unread prompt is removed');

    await scroller.scrollTo(450);
    const firstVisible = scroller.visibleIds[0]!;
    const beforePrepend = scroller.itemTop(firstVisible);
    state.tasks = [task(-2), task(-1), ...state.tasks];
    await rerender();
    await scroller.settle();
    assert.true(
      Math.abs(scroller.itemTop(firstVisible) - beforePrepend) < 2,
      'Joinery preserves the visible row after prepending history',
    );

    state.focus = 'turn-3';
    await rerender();
    await scroller.settle();
    assert.true(await scroller.isFocusedAt(scroller.item('turn-3')));
    assert.true(scroller.isItemVisible('turn-3'));
    assert.strictEqual(window.scrollY, 0, 'focus does not scroll the document');
  });
});
