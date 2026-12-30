import { module, test } from 'qunit';
import { setupRenderingTest } from 'ember-qunit';
import { render, getRootElement, waitUntil } from '@ember/test-helpers';
import { ember } from '@harnessed-ts/ember';
import { RadioGroupHarness, CheckboxHarness, ButtonHarness } from '@ember-joinery/test-support';
import { FormHarness } from '@ember-formwright/test-support';
import QuestionForm from './question-form';
import { QuestionFormHarness } from './question-form.harness';
import type { components } from '../api/schema';

async function renderVisibleChoices() {
  const request = {
    id: 'question-wire-1',
    questions: [
      { text: 'Choose one', multiple: false, choices: ['First', 'Second'] },
      { text: 'Choose several', multiple: true, choices: ['Blue', 'Green'] },
    ],
  };
  const sent: components['schemas']['QuestionAnswer'][] = [];
  const answer = async (value: components['schemas']['QuestionAnswer']) => {
    sent.push(value);
    if (sent.length === 1) {
      throw new Error('uncertain network response');
    }
  };
  await render(
    <template>
      <QuestionForm @request={{request}} @answer={{answer}} @disabled={{false}} />
    </template>,
  );
  const form = new QuestionFormHarness(ember());
  const lifecycle = new FormHarness('question-wire-1');
  const single = new RadioGroupHarness('question-wire-1-0');
  const blue = new CheckboxHarness('question-wire-1-1-0');
  const green = new CheckboxHarness('question-wire-1-1-1');
  const button = new ButtonHarness('send-answers');
  return { sent, form, lifecycle, single, blue, green, button };
}

async function checkEmptyAnswers(
  assert: Assert,
  { lifecycle, button, sent }: Awaited<ReturnType<typeof renderVisibleChoices>>,
) {
  assert.strictEqual(getRootElement().querySelectorAll('legend').length, 2);
  assert.true(button.isDisabled, 'empty answers cannot send');
  await lifecycle.submit();
  assert.deepEqual(
    lifecycle.errors,
    ['Answer every question.'],
    'Formwright validates even programmatic submit',
  );
  assert.strictEqual(sent.length, 0);
}

async function fillVisibleChoices(
  assert: Assert,
  { form, single, blue, green }: Awaited<ReturnType<typeof renderVisibleChoices>>,
) {
  await single.choose('First');
  await form.write(0, 'my own answer');
  assert.strictEqual(single.value, null, 'free text clears a single choice');
  await single.choose('Second');
  assert.strictEqual(await form.draft(0), '', 'a single choice clears free text');
  await blue.check();
  await green.check();
  await green.uncheck();
  await form.write(1, ' plus detail ');
}

module('Question answers | Ember + Harnessed', function (hooks) {
  setupRenderingTest(hooks);

  test('typing an answer keeps focus on the same textarea', async function (assert) {
    const request = {
      id: 'free-text-answer',
      questions: [{ text: 'Describe the change', multiple: false, choices: [] }],
    };
    const answer = async () => {};
    await render(
      <template>
        <QuestionForm @request={{request}} @answer={{answer}} @disabled={{false}} />
      </template>,
    );

    const form = new QuestionFormHarness(ember());
    const textarea = getRootElement().querySelector('textarea')!;
    textarea.focus();
    assert.true(document.activeElement === textarea, 'the textarea receives focus');

    await form.write(0, 'a');
    assert.true(document.activeElement === textarea, 'the first input keeps the textarea focused');
    await form.write(0, 'ab');
    assert.true(document.activeElement === textarea, 'subsequent input keeps the textarea focused');
    assert.strictEqual(await form.draft(0), 'ab');
  });

  test('all-visible choices preserve wire identity and drafts after uncertain delivery', async function (assert) {
    const choices = await renderVisibleChoices();
    await checkEmptyAnswers(assert, choices);
    await fillVisibleChoices(assert, choices);
    const { sent, form, single, blue, button } = choices;
    await button.click();
    assert.deepEqual(sent[0], {
      question_id: 'question-wire-1',
      answers: [['Second'], ['Blue', 'plus detail']],
    });
    assert.true((await form.notice()).includes('Delivery could not be confirmed'));
    assert.strictEqual(single.value, 'Second');
    assert.true(blue.isChecked);
    assert.strictEqual(
      await form.draft(1),
      ' plus detail ',
      'uncertain send keeps the complete editable draft',
    );
    assert.false(button.isDisabled, 'caller may retry after reconciliation');
    await button.click();
    assert.deepEqual(sent[1], sent[0], 'same correlated answer identity on retry');
  });

  test('Formwright owns in-flight state and prevents duplicate answers', async function (assert) {
    const request = {
      id: 'pending-answer',
      questions: [{ text: 'Your answer', multiple: false, choices: [] }],
    };
    let finish!: () => void;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    let calls = 0;
    const answer = async () => {
      calls++;
      await pending;
    };
    await render(
      <template>
        <QuestionForm @request={{request}} @answer={{answer}} @disabled={{false}} />
      </template>,
    );
    const form = new QuestionFormHarness(ember());
    const lifecycle = new FormHarness('pending-answer');
    const button = new ButtonHarness('send-answers');
    await form.write(0, 'Retain this answer');
    const submission = button.click();
    let duplicate: Promise<void> | undefined;
    try {
      await waitUntil(() => lifecycle.isSubmitting);
      assert.true(button.isDisabled);
      assert.false(await form.field(0).isEnabled(), 'fieldset disables editing during send');
      duplicate = lifecycle.submit();
      assert.strictEqual(calls, 1);
    } finally {
      finish();
      await Promise.all([submission, duplicate]);
    }
    assert.false(lifecycle.isSubmitting);
    assert.strictEqual(await form.draft(0), 'Retain this answer');
    assert.strictEqual(calls, 1);
  });
});
