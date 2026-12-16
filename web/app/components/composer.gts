import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { modifier } from 'ember-modifier';
import { cancel, schedule } from '@ember/runloop';
import { Icon, Button } from './ui';
import { CornerDownLeft, LoaderCircle, Send } from 'lucide';
import { operatorStorageKey } from '../api/operator-session';
const DRAFT_PREFIX = 'briquettes:draft:';
function readDraft(id: string) {
  try {
    return localStorage.getItem(operatorStorageKey(DRAFT_PREFIX) + id) ?? '';
  } catch {
    return '';
  }
}
export function transferDraft(sourceId: string, destinationId: string, text: string) {
  const prefix = operatorStorageKey(DRAFT_PREFIX);
  try {
    const destination = localStorage.getItem(prefix + destinationId);
    if (destination && destination !== text) return destination;
    localStorage.setItem(prefix + destinationId, text);
    if (localStorage.getItem(prefix + sourceId) === text)
      localStorage.removeItem(prefix + sourceId);
  } catch {
    /* The route also carries drafts while storage is unavailable. */
  }
  return text;
}
export default class Composer extends Component<{
  Args: {
    contextId: string;
    focus?: boolean;
    send: (text: string) => Promise<void>;
    disabled: boolean;
    initialDraft?: string;
    draftChanged?: (text: string) => void;
    recovery?: { messageID: string; text: string };
    recovered?: () => void;
  };
}> {
  @tracked text = readDraft(this.args.contextId) || this.args.initialDraft || '';
  @tracked sending = false;
  @tracked notice = '';
  private shouldFocus = false;
  // Each Edit click supplies a fresh recovery attempt, even for the same message.
  lastRecovery?: { messageID: string; text: string };
  setup = modifier(
    (
      element: HTMLTextAreaElement,
      [focus, recovery]: [boolean | undefined, { messageID: string; text: string } | undefined],
    ) => {
      const pending = schedule('afterRender', () => {
        if (this.isDestroying) return;
        const shouldFocus = focus !== false;
        if (shouldFocus && !this.shouldFocus) element.focus({ preventScroll: true });
        this.shouldFocus = shouldFocus;
        if (recovery && recovery !== this.lastRecovery) {
          this.lastRecovery = recovery;
          if (this.text)
            this.notice =
              'A newer draft is already open. Copy the message above to keep both drafts.';
          else {
            this.update(recovery.text);
            this.args.recovered?.();
            this.notice = '';
          }
          element.focus({ preventScroll: true });
        }
      });
      return () => cancel(pending);
    },
  );
  update = (text: string) => {
    this.text = text;
    this.args.draftChanged?.(text);
    try {
      localStorage.setItem(operatorStorageKey(DRAFT_PREFIX) + this.args.contextId, text);
    } catch {
      /* The mounted composer retains the draft. */
    }
  };
  change = (event: Event) => this.update((event.target as HTMLTextAreaElement).value);
  submit = async (event?: Event) => {
    event?.preventDefault();
    if (!this.text.trim() || this.sending || this.args.disabled) return;
    this.sending = true;
    this.notice = '';
    const submitted = this.text;
    this.update('');
    try {
      await this.args.send(submitted);
    } finally {
      if (!this.isDestroying) this.sending = false;
    }
  };
  keydown = (event: KeyboardEvent) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      void this.submit();
    }
  };
  get blocked() {
    return this.args.disabled || this.sending || !this.text.trim();
  }
  <template>
    <div class='composer-wrap' data-testid='composer'>
      {{#if this.notice}}
        <p class='composer-error' role='status'>{{this.notice}}</p>
      {{/if}}
      <form class='composer {{if this.sending "is-sending"}}' {{on 'submit' this.submit}}>
        <label class='sr-only' for='foreman-message'>Message the foreman</label>
        <textarea
          id='foreman-message'
          value={{this.text}}
          placeholder='Talk to your foreman…'
          rows='3'
          {{this.setup @focus @recovery}}
          {{on 'input' this.change}}
          {{on 'keydown' this.keydown}}
        ></textarea>
        <div class='composer-actions'>
          <span>
            <span class='composer-dot'></span>
            Foreman
            <span class='composer-shortcut'>
              <kbd>Enter</kbd>
              to send ·
              <kbd>Shift</kbd>
              <Icon @icon={{CornerDownLeft}} @size={{12}} />
              for a new line
            </span>
          </span>
          <Button
            @name='send-message'
            type='submit'
            class='send-button'
            aria-label='Send message'
            disabled={{this.blocked}}
          >
            <Icon
              @icon={{if this.sending LoaderCircle Send}}
              @size={{17}}
              class={{if this.sending 'spin'}}
            />
          </Button>
        </div>
      </form>
      <p class='composer-hint'>The foreman coordinates your team. You stay in control.</p>
    </div>
  </template>
}
