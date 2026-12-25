import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { fn } from '@ember/helper';
import { Form, type ErrorMap } from '@ember-formwright/ember';
import { Checkbox, type CheckedState } from '@ember-joinery/primitives/checkbox';
import { RadioGroup } from '@ember-joinery/primitives/radio-group';
import type { components } from '../api/schema';
import { Button, or } from './ui';

type Request = components['schemas']['QuestionRequest'];
type Draft = { selected: string[][]; text: string[] };

class QuestionField extends Component<{
  Args: {
    question: QuestionForm['questions'][number];
    disabled: boolean;
    choose: (index: number, choice: string, checked?: CheckedState) => void;
    changeText: (index: number, event: Event) => void;
  };
}> {
  <template>
    <fieldset disabled={{@disabled}}>
      <legend>{{@question.text}}</legend>
      {{#if @question.multiple}}
        {{#each @question.choices key='name' as |c|}}
          <Checkbox
            @name={{c.name}}
            @checked={{c.checked}}
            @disabled={{@disabled}}
            @onCheckedChange={{fn @choose @question.index c.choice}}
            class='question-choice'
          >
            <span class='question-choice-mark' aria-hidden='true'></span>
            {{c.choice}}
          </Checkbox>
        {{/each}}
      {{else}}
        <RadioGroup
          @name={{@question.name}}
          @value={{@question.chosen}}
          @disabled={{@disabled}}
          @onValueChange={{fn @choose @question.index}}
          aria-label={{@question.text}}
          as |group|
        >
          {{#each @question.choices key='name' as |c|}}
            <group.Item @value={{c.choice}} class='question-choice'>
              <span class='question-choice-mark' aria-hidden='true'></span>
              {{c.choice}}
            </group.Item>
          {{/each}}
        </RadioGroup>
      {{/if}}
      <label class='question-free-text'>
        <span>{{if @question.choices.length 'Or answer in your own words' 'Your answer'}}</span>
        <textarea
          rows='2'
          value={{@question.textValue}}
          {{on 'input' (fn @changeText @question.index)}}
        ></textarea>
      </label>
    </fieldset>
  </template>
}

export default class QuestionForm extends Component<{
  Args: {
    request: Request;
    answer: (answer: components['schemas']['QuestionAnswer']) => Promise<void>;
    disabled: boolean;
  };
}> {
  @tracked draft: Draft = {
    selected: this.args.request.questions.map(() => []),
    text: this.args.request.questions.map(() => ''),
  };
  @tracked error = '';
  get questions() {
    return this.args.request.questions.map((q, index) => ({
      ...q,
      index,
      name: this.args.request.id + '-' + index,
      chosen: this.draft.selected[index]?.[0] ?? null,
      choices: q.choices.map((choice, choiceIndex) => ({
        choice,
        name: this.args.request.id + '-' + index + '-' + choiceIndex,
        checked: this.draft.selected[index]?.includes(choice),
      })),
      textValue: this.draft.text[index],
    }));
  }
  choose = (index: number, choice: string, checked: CheckedState = true) => {
    const multiple = this.args.request.questions[index]!.multiple;
    this.draft = {
      selected: this.draft.selected.map((values, i) =>
        i !== index
          ? values
          : multiple
            ? checked === true
              ? [...values, choice]
              : values.filter((v) => v !== choice)
            : [choice],
      ),
      text: this.draft.text.map((v, i) => (i === index && !multiple ? '' : v)),
    };
  };
  changeText = (index: number, event: Event) => {
    this.draft = {
      text: this.draft.text.map((v, i) =>
        i === index ? (event.target as HTMLTextAreaElement).value : v,
      ),
      selected: this.draft.selected.map((v, i) =>
        i === index && !this.args.request.questions[index]!.multiple ? [] : v,
      ),
    };
  };
  answers = (draft: Draft) =>
    draft.selected.map((values, index) =>
      draft.text[index]?.trim()
        ? this.args.request.questions[index]!.multiple
          ? [...values, draft.text[index]!.trim()]
          : [draft.text[index]!.trim()]
        : values,
    );
  validate = (draft: Draft): ErrorMap<Draft> =>
    this.answers(draft).some((a) => !a.length) ? { '': ['Answer every question.'] } : {};
  get incomplete() {
    return this.args.disabled || Boolean(this.validate(this.draft)['']?.length);
  }
  canSubmit = () => !this.args.disabled;
  submit = async (draft: Draft) => {
    this.error = '';
    await this.args.answer({ question_id: this.args.request.id, answers: this.answers(draft) });
  };
  failed = () => {
    this.error =
      'Delivery could not be confirmed. Check the conversation before sending these answers again.';
  };
  <template>
    <Form
      @model={{this.draft}}
      @name={{@request.id}}
      @validator={{this.validate}}
      @onSubmit={{this.submit}}
      @willSubmit={{this.canSubmit}}
      @failedSubmit={{this.failed}}
      @resetOnDestroy={{false}}
      class='question-form'
      data-testid='question-form'
      as |f|
    >
      <h2>The foreman needs your input</h2>
      {{#each this.questions key='name' as |question|}}
        <QuestionField
          @question={{question}}
          @disabled={{or @disabled f.state.isSubmitting}}
          @choose={{this.choose}}
          @changeText={{this.changeText}}
        />
      {{/each}}
      {{#if this.error}}
        <p role='alert' class='error-text'>{{this.error}}</p>
      {{/if}}
      <f.Errors />
      <div class='question-actions'>
        <Button
          @name='send-answers'
          type='submit'
          class='button primary'
          disabled={{or this.incomplete f.state.isSubmitting}}
        >
          {{if f.state.isSubmitting 'Sending…' 'Send answers'}}
        </Button>
      </div>
    </Form>
  </template>
}
