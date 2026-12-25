import Component from '@glimmer/component';
import { on } from '@ember/modifier';
import { tracked } from '@glimmer/tracking';
import { WorkStatus } from '../status';
import { Button, Modal } from './ui';

export default class WorkItemStatusControl extends Component<{
  Args: {
    title: string;
    status: WorkStatus;
    submit: (status: WorkStatus, summary: string) => Promise<void>;
  };
}> {
  readonly outcomes = [WorkStatus.Completed, WorkStatus.Canceled];
  @tracked expanded = false;
  @tracked outcome?: WorkStatus;
  @tracked summary = '';
  @tracked pending = false;

  get isOpen() {
    return this.args.status === WorkStatus.Open;
  }
  get dialogOpen() {
    return this.isOpen && Boolean(this.outcome);
  }
  get completing() {
    return this.outcome === WorkStatus.Completed;
  }
  get triggerLabel() {
    return `Work item status: ${this.args.status.label}`;
  }
  toggle = (event: MouseEvent) => {
    this.expanded = !this.expanded;
    if (this.expanded) (event.currentTarget as HTMLButtonElement).focus();
  };
  closeOnBlur = (event: FocusEvent) => {
    const control = event.currentTarget as HTMLElement;
    if (!control.contains(event.relatedTarget as Node | null)) this.expanded = false;
  };
  closeOnEscape = (event: KeyboardEvent) => {
    if (!this.expanded || event.key !== 'Escape') return;
    event.preventDefault();
    (event.currentTarget as HTMLElement).querySelector('button')?.focus();
    this.expanded = false;
  };
  select = (outcome: WorkStatus, event: MouseEvent) => {
    (event.currentTarget as HTMLElement)
      .closest('.work-status-control')
      ?.querySelector('button')
      ?.focus();
    this.expanded = false;
    if (outcome === WorkStatus.Open) return;
    this.summary = '';
    this.outcome = outcome;
  };
  change = (open: boolean) => {
    if (!open && !this.pending) this.outcome = undefined;
  };
  dismiss = () => this.change(false);
  update = (event: Event) => {
    this.summary = (event.currentTarget as HTMLTextAreaElement).value;
  };
  confirm = async () => {
    if (!this.outcome || this.pending || !this.isOpen) return;
    this.pending = true;
    try {
      await this.args.submit(this.outcome, this.summary);
    } finally {
      if (!this.isDestroying) {
        this.pending = false;
        this.outcome = undefined;
      }
    }
  };

  <template>
    <div
      class='work-status-control'
      data-testid='work-item-status-control'
      {{on 'focusout' this.closeOnBlur}}
      {{on 'keydown' this.closeOnEscape}}
    >
      {{#if this.isOpen}}
        <Button
          @name='work-item-status'
          class='button work-status-trigger'
          data-testid='work-item-status'
          aria-label={{this.triggerLabel}}
          aria-expanded={{if this.expanded 'true' 'false'}}
          {{on 'click' this.toggle}}
        >
          <span class='status-pill-dot' aria-hidden='true'></span>
          {{@status.label}}
          <span class='status-chevron' aria-hidden='true'></span>
        </Button>
        {{#if this.expanded}}
          <div class='work-status-options'>
            <Button
              data-outcome='open'
              aria-current='true'
              {{on 'click' (fn this.select WorkStatus.Open)}}
            >
              <span class='status-pill-dot' aria-hidden='true'></span>
              Open
              <span aria-hidden='true'>✓</span>
            </Button>
            {{#each this.outcomes as |outcome|}}
              <Button data-outcome={{outcome.value}} {{on 'click' (fn this.select outcome)}}>
                <span class='status-pill-dot' aria-hidden='true'></span>
                {{outcome.label}}
              </Button>
            {{/each}}
          </div>
        {{/if}}
      {{else}}
        <span
          class='button work-status-result'
          data-testid='work-item-status'
          data-outcome={{@status.value}}
        >
          <span class='status-pill-dot' aria-hidden='true'></span>
          {{@status.label}}
        </span>
      {{/if}}
    </div>
    <Modal
      @open={{this.dialogOpen}}
      @change={{this.change}}
      @dismissDisabled={{this.pending}}
      @title={{if this.completing 'Complete this work item?' 'Cancel this work item?'}}
      @description={{if
        this.completing
        'Agents can still have active work. Briquettes will close the work item and schedule sandbox deletion. Conversation history remains available.'
        'Briquettes will stop queued work and request cancellation of active agent messages. Conversation history remains available.'
      }}
    >
      <div class='closure-item' data-outcome={{this.outcome.value}}><strong
        >{{@title}}</strong></div>
      {{#unless this.completing}}
        <p class='cancel-note'>Cancellation is best effort if an agent is unavailable.</p>
      {{/unless}}
      <label class='closure-summary-input'>
        {{if this.completing 'Completion summary (optional)' 'Cancellation message (optional)'}}
        <textarea rows='3' disabled={{this.pending}} {{on 'input' this.update}}></textarea>
      </label>
      <p role='status' class='sr-only'>{{if this.pending 'Requesting closure…'}}</p>
      <div class='dialog-actions'>
        <Button class='button secondary' disabled={{this.pending}} {{on 'click' this.dismiss}}>
          Keep open
        </Button>
        <Button
          @name='confirm-closure'
          class={{if this.completing 'button primary' 'button danger'}}
          disabled={{this.pending}}
          {{on 'click' this.confirm}}
        >
          {{if
            this.pending
            'Requesting…'
            (if this.completing 'Complete work item' 'Cancel work item')
          }}
        </Button>
      </div>
    </Modal>
  </template>
}
