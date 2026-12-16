import type { TOC } from '@ember/component/template-only';
import { on } from '@ember/modifier';
import { Popover } from '@ember-joinery/primitives/popover';
import { ChevronDown, LogOut, UserRound } from 'lucide';
import { Icon } from './ui';

type AccountArgs = {
  login?: string;
  pending: boolean;
  error: string;
  onSignOut: () => Promise<void>;
};

const AccountActions: TOC<{ Args: AccountArgs }> = <template>
  <div class='account-actions'>
    {{#if @login}}
      <p class='account-login' title={{@login}}>@{{@login}}</p>
    {{/if}}
    <button
      class='account-action'
      type='button'
      aria-disabled={{if @pending 'true' 'false'}}
      {{on 'click' @onSignOut}}
    >
      <Icon @icon={{LogOut}} @size={{17}} />
      {{if @pending 'Signing out…' 'Sign out'}}
    </button>
    {{#if @error}}
      <p class='account-error' role='alert'>{{@error}}</p>
    {{/if}}
  </div>
</template>;

const WorkspaceAccount: TOC<{ Args: AccountArgs & { inline?: boolean } }> = <template>
  {{#let
    (component AccountActions login=@login pending=@pending error=@error onSignOut=@onSignOut)
    as |Actions|
  }}
    {{#if @inline}}
      <section class='drawer-account' aria-label='Account'>
        <Actions />
      </section>
    {{else}}
      <Popover as |p|>
        <p.Trigger class='account-trigger'>
          <Icon @icon={{UserRound}} @size={{17}} />
          Account
          <Icon @icon={{ChevronDown}} @size={{15}} />
        </p.Trigger>
        <p.Content @side='top' @sideOffset={{8}} class='account-popover'>
          <Actions />
        </p.Content>
      </Popover>
    {{/if}}
  {{/let}}
</template>;

export default WorkspaceAccount;
