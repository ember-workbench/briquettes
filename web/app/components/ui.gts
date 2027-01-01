import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import { tracked } from '@glimmer/tracking';
import { registerDestructor } from '@ember/destroyable';
import { on } from '@ember/modifier';
import { htmlSafe } from '@ember/template';
import { LinkTo } from '@ember/routing';
import { Marked } from 'marked';
import DOMPurify from 'isomorphic-dompurify';
import Icon from '@ember-joinery/ember/components/icon';
import Button, { asButton } from '@ember-joinery/ember/components/button';
import Badge from '@ember-joinery/ember/components/badge';
import InputGroup from '@ember-joinery/ember/components/input-group';
import { Dialog } from '@ember-joinery/primitives/dialog';
import {
  AlertCircle,
  Check,
  Circle,
  LoaderCircle,
  X,
  Copy,
  Search,
  ChevronRight,
  ArrowLeft,
} from 'lucide';
import type { BadgeStatus } from '../status';
import { readTimestamp } from '../api/timestamp';
import briquettesMark from '../assets/briquettes.svg?no-inline';

export { Icon, Button };
export const eq = (a: unknown, b: unknown) => a === b;
export const or = (...values: unknown[]) => values.some(Boolean);
export const time = (value?: string) => {
  const timestamp = readTimestamp(value);
  if (!timestamp) {
    return '';
  }
  return new Intl.DateTimeFormat(undefined, {
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  }).format(timestamp.epochMilliseconds);
};
const escapeHTML = (text: string) =>
  text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;');
const renderer = new Marked({
  gfm: true,
  renderer: {
    html({ text }) {
      return escapeHTML(text);
    },
    link({ href, title, tokens }) {
      return `<a href="${escapeHTML(href)}"${title ? ` title="${escapeHTML(title)}"` : ''} target="_blank" rel="noopener noreferrer">${this.parser.parseInline(tokens)}</a>`;
    },
  },
});
const markdown = (text: string) =>
  htmlSafe(
    DOMPurify.sanitize(renderer.parse(text, { async: false }), {
      FORBID_TAGS: ['style', 'script', 'iframe', 'object', 'form'],
      ADD_ATTR: ['target', 'rel'],
    }),
  );
export const Markdown: TOC<{ Args: { text: string; class?: string } }> = <template>
  <div class={{if @class @class 'markdown'}}>{{markdown @text}}</div>
</template>;
export class Status extends Component<{ Args: { value: BadgeStatus | string } }> {
  get status() {
    const value = this.args.value;
    return typeof value === 'string' ? { value, label: value, icon: Circle } : value;
  }
  <template>
    <Badge @variant='ghost' class='status status-{{this.status.value}}'>
      <Icon @icon={{this.status.icon}} @size={{13}} />
      {{this.status.label}}
    </Badge>
  </template>
}
export class StatusPill extends Component<{
  Args: { value: BadgeStatus | string; label?: string };
}> {
  get state() {
    return typeof this.args.value === 'string' ? this.args.value : this.args.value.value;
  }
  get label() {
    return (
      this.args.label ??
      (typeof this.args.value === 'string' ? this.args.value : this.args.value.label)
    );
  }
  <template>
    <Badge @variant='outline' class='status-pill status-pill-{{this.state}}'>
      <span class='status-pill-dot' aria-hidden='true'></span>{{this.label}}
    </Badge>
  </template>
}
export const Loading: TOC<{ Args: { label?: string } }> = <template>
  <div class='loading' role='status'>
    <Icon @icon={{LoaderCircle}} @size={{22}} class='spin' />
    <span>{{if @label @label 'Loading workspace'}}…</span>
  </div>
</template>;
export const Failure: TOC<{ Args: { message?: string; retry: () => unknown } }> = <template>
  <div class='failure' role='alert'>
    <Icon @icon={{AlertCircle}} @size={{20}} />
    <div>
      <strong>{{if @message @message 'Briquettes is unavailable'}}</strong>
      <p>Your work is retained. Try connecting again.</p>
      <Button class='button secondary' {{on 'click' @retry}}>Try again</Button>
    </div>
  </div>
</template>;
export const FormError: TOC<{ Args: { message: string } }> = <template>
  <div class='form-error' role='alert'>
    <Icon @icon={{AlertCircle}} @size={{18}} aria-hidden='true' />
    <span>{{@message}}</span>
  </div>
</template>;
export const DirectorySearch: TOC<{
  Args: {
    name: string;
    label: string;
    placeholder: string;
    value: string;
    onValueChange: (value: string) => void;
  };
}> = <template>
  <InputGroup class='directory-search' as |g|>
    <g.Input
      @name={{@name}}
      @value={{@value}}
      @onValueChange={{@onValueChange}}
      aria-label={{@label}}
      placeholder={{@placeholder}}
    />
    <g.Addon><Icon @icon={{Search}} @size={{18}} /></g.Addon>
  </InputGroup>
</template>;
export const DirectoryCardAction: TOC<{ Args: { label: string } }> = <template>
  <span class='directory-card-action' aria-hidden='true'>{{@label}}<Icon
      @icon={{ChevronRight}}
      @size={{15}}
    /></span>
</template>;
// Put this link in page.Nav at the top of a detail page header.
export const PageBackLink: TOC<{ Args: { route: string; label: string } }> = <template>
  <LinkTo class='page-back-link' @route={{@route}} {{asButton variant='ghost' size='sm'}}>
    <Icon @icon={{ArrowLeft}} @size={{16}} />
    {{@label}}
  </LinkTo>
</template>;
export const Breadcrumb: TOC<{ Args: { route: string; section: string; title: string } }> =
  <template>
    <div class='breadcrumb'>
      <LinkTo @route={{@route}}>{{@section}}</LinkTo>
      <span aria-hidden='true'>/</span>
      <span>{{@title}}</span>
    </div>
  </template>;
export const Brand: TOC<{ Element: HTMLAnchorElement }> = <template>
  <LinkTo class='brand' @route='work-items' aria-label='Briquettes home' ...attributes>
    <span class='brand-mark' aria-hidden='true'>
      <img src={{briquettesMark}} alt='' width='39' height='39' />
    </span>
    <span class='brand-second'>Briquettes<span class='brand-period'>.</span></span>
  </LinkTo>
</template>;
interface CopyTextSignature {
  Args: { text: string };
}

export const CopyIcons = <template>
  <svg width='0' height='0' aria-hidden='true' class='copy-icon-definitions'>
    <defs>
      <symbol id='copy-icon' viewBox='0 0 24 24'><Icon @icon={{Copy}} /></symbol>
      <symbol id='copied-icon' viewBox='0 0 24 24'><Icon @icon={{Check}} /></symbol>
    </defs>
  </svg>
</template>;

export class CopyText extends Component<CopyTextSignature> {
  @tracked copied = false;
  timer?: ReturnType<typeof setTimeout>;
  constructor(...args: ConstructorParameters<typeof Component<CopyTextSignature>>) {
    super(...args);
    registerDestructor(this, () => clearTimeout(this.timer));
  }
  copy = async () => {
    try {
      await navigator.clipboard.writeText(this.args.text);
      if (this.isDestroying) {
        return;
      }
      this.copied = true;
      clearTimeout(this.timer);
      this.timer = setTimeout(() => {
        this.copied = false;
      }, 1800);
    } catch {
      if (!this.isDestroying) {
        this.copied = false;
      }
    }
  };
  <template>
    <button
      type='button'
      class='icon-button copy-button'
      aria-label={{if this.copied 'Copied' 'Copy message'}}
      {{on 'click' this.copy}}
    >
      <svg width='14' height='14' viewBox='0 0 24 24' aria-hidden='true'>
        <use href={{if this.copied '#copied-icon' '#copy-icon'}} />
      </svg>
    </button>
  </template>
}

export class Modal extends Component<{
  Args: {
    open: boolean;
    change: (open: boolean) => void;
    title: string;
    description: string;
    navigation?: boolean;
    dismissDisabled?: boolean;
  };
  Blocks: { default: [] };
}> {
  opener: HTMLElement | null = null;
  opened = () => {
    this.opener = document.activeElement as HTMLElement;
  };
  closed = (event: Event) => {
    event.preventDefault();
    (this.opener?.isConnected ? this.opener : document.getElementById('main-content'))?.focus();
  };
  <template>
    <Dialog @open={{@open}} @onOpenChange={{@change}} as |d|>
      <d.Overlay class='dialog-overlay' />
      <d.Content
        class={{if @navigation 'mobile-navigation' 'dialog-content'}}
        @onOpenAutoFocus={{this.opened}}
        @onCloseAutoFocus={{this.closed}}
      >
        <div class={{if @navigation 'drawer-heading' 'dialog-heading'}}>
          <d.Title class={{if @navigation 'sr-only'}}>{{@title}}</d.Title>
          <d.Close
            class={{if @navigation 'icon-button drawer-close' 'icon-button'}}
            aria-label={{if @navigation 'Close navigation' 'Close dialog'}}
            disabled={{@dismissDisabled}}
          >
            <Icon @icon={{X}} @size={{19}} />
          </d.Close>
        </div>
        <d.Description class={{if @navigation 'sr-only'}}>{{@description}}</d.Description>
        {{yield}}
      </d.Content>
    </Dialog>
  </template>
}
