import Component from '@glimmer/component';
import { on } from '@ember/modifier';
import { tracked } from '@glimmer/tracking';
import { canCancelWork, WorkStatus } from '../status';
import { Button, Modal } from './ui';

const completionCopy = {
  title: 'Complete this work item?',
  description:
    'Agents can still have active work. Briquettes will close the work item and schedule sandbox deletion. Conversation history remains available.',
  label: 'Completion summary (optional)',
  buttonClass: 'button primary',
  confirm: 'Complete work item',
};
const cancellationCopy = {
  title: 'Cancel this work item?',
  description:
    'Briquettes will stop queued work and request cancellation of active agent messages. Conversation history remains available.',
  label: 'Cancellation message (optional)',
  buttonClass: 'button danger',
  confirm: 'Cancel work item',
};

class WorkItemClosureDialog extends Component<{
  Args: {
    title: string;
    outcome?: WorkStatus;
    open: boolean;
    pending: boolean;
    change: (open: boolean) => void;
    update: (event: Event) => void;
    dismiss: () => void;
    confirm: () => Promise<void>;
  };
}> {
  get completing() {
    return this.args.outcome === WorkStatus.Completed;
  }

  get copy() {
    return this.completing ? completionCopy : cancellationCopy;
  }

  get confirmLabel() {
    return this.args.pending ? 'Requesting…' : this.copy.confirm;
  }

  <template>
    <Modal
      @open={{@open}}
      @change={{@change}}
      @dismissDisabled={{@pending}}
      @title={{this.copy.title}}
      @description={{this.copy.description}}
    >
      <div class='closure-item' data-outcome={{@outcome.value}}><strong>{{@title}}</strong></div>
      {{#unless this.completing}}
        <p class='cancel-note'>Cancellation is best effort if an agent is unavailable.</p>
      {{/unless}}
      <label class='closure-summary-input'>
        {{this.copy.label}}
        <textarea rows='3' disabled={{@pending}} {{on 'input' @update}}></textarea>
      </label>
      <p role='status' class='sr-only'>{{if @pending 'Requesting closure…'}}</p>
      <div class='dialog-actions'>
        <Button class='button secondary' disabled={{@pending}} {{on 'click' @dismiss}}>
          Keep open
        </Button>
        <Button
          @name='confirm-closure'
          class={{this.copy.buttonClass}}
          disabled={{@pending}}
          {{on 'click' @confirm}}
        >
          {{this.confirmLabel}}
        </Button>
      </div>
    </Modal>
  </template>
}

export default class WorkItemStatusControl extends Component<{
  Args: {
    title: string;
    status: WorkStatus;
    submit: (status: WorkStatus, summary: string) => Promise<void>;
  };
}> {
  get outcomes() {
    return this.args.status === WorkStatus.Open
      ? [WorkStatus.Completed, WorkStatus.Canceled]
      : [WorkStatus.Canceled];
  }
  @tracked expanded = false;
  @tracked outcome?: WorkStatus;
  @tracked summary = '';
  @tracked pending = false;

  get canChange() {
    return canCancelWork(this.args.status);
  }
  get dialogOpen() {
    return this.canChange && Boolean(this.outcome);
  }
  get triggerLabel() {
    return `Work item status: ${this.args.status.label}`;
  }
  toggle = (event: MouseEvent) => {
    this.expanded = !this.expanded;
    if (this.expanded) {
      (event.currentTarget as HTMLButtonElement).focus();
    }
  };
  closeOnBlur = (event: FocusEvent) => {
    const control = event.currentTarget as HTMLElement;
    if (!control.contains(event.relatedTarget as Node | null)) {
      this.expanded = false;
    }
  };
  closeOnEscape = (event: KeyboardEvent) => {
    if (!this.expanded || event.key !== 'Escape') {
      return;
    }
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
    if (outcome === this.args.status) {
      return;
    }
    this.summary = '';
    this.outcome = outcome;
  };
  change = (open: boolean) => {
    if (!open && !this.pending) {
      this.outcome = undefined;
    }
  };
  dismiss = () => this.change(false);
  update = (event: Event) => {
    this.summary = (event.currentTarget as HTMLTextAreaElement).value;
  };
  confirm = async () => {
    if (!this.outcome || this.pending || !this.canChange) {
      return;
    }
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
    {{! The handlers close the menu for the buttons inside. The container is not a control. }}
    {{! eslint-disable-next-line ember/template-no-invalid-interactive }}
    <div
      class='work-status-control'
      data-testid='work-item-status-control'
      {{on 'focusout' this.closeOnBlur}}
      {{on 'keydown' this.closeOnEscape}}
    >
      {{#if this.canChange}}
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
              data-outcome={{@status.value}}
              aria-current='true'
              {{on 'click' (fn this.select @status)}}
            >
              <span class='status-pill-dot' aria-hidden='true'></span>
              {{@status.label}}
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
    <WorkItemClosureDialog
      @title={{@title}}
      @outcome={{this.outcome}}
      @open={{this.dialogOpen}}
      @pending={{this.pending}}
      @change={{this.change}}
      @update={{this.update}}
      @dismiss={{this.dismiss}}
      @confirm={{this.confirm}}
    />
  </template>
}
