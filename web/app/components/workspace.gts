import Component from '@glimmer/component';
import type Owner from '@ember/owner';
import { WorkStatus } from '../status';
import { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import type RouterService from '@ember/routing/router-service';
import { registerDestructor } from '@ember/destroyable';
import { Menu, MessageSquare, Layers, Plus } from 'lucide';
import type Reads from '../services/reads';
import { Brand, Modal, Icon, eq } from './ui';
import WorkspaceAccount from './workspace-account';
import { operatorID, operatorLogin, signOut, watchSessionExpiry } from '../api/operator-session';

type NavigationArgs = { onNavigate?: () => void };

class NavigationContent extends Component<{ Args: NavigationArgs; Blocks: { default: [] } }> {
  @service declare reads: Reads;
  @service declare router: RouterService;
  readonly conversations;
  readonly work;
  constructor(owner: Owner, args: NavigationArgs) {
    super(owner, args);
    this.conversations = this.reads.conversations(this);
    this.work = this.reads.work(this);
  }
  get recent() {
    return this.conversations.data?.pages.flatMap((p) => p.items).slice(0, 7) ?? [];
  }
  get activeRecentID() {
    const route = this.router.currentRoute?.find((route) => route.name === 'conversation');
    const id = route?.params?.id;
    if (!id) return;
    if (this.recent.some((item) => item.id === id)) return id;

    const scope = this.router.currentRoute?.queryParams.work_item_id;
    const linked = this.work.data?.items.find(
      (item) =>
        (!scope || item.id === scope) &&
        Object.values(item.experts).some((expert) => expert.session_id === id),
    );
    return linked?.foreman.session_id;
  }
  get openCount() {
    return this.work.data?.items.filter((i) => i.status === WorkStatus.Open.value).length;
  }
  get conversationActive() {
    return !!this.router.currentRoute?.find((route) =>
      ['conversations', 'new-conversation', 'conversation'].includes(route.name),
    );
  }
  get workActive() {
    return ['work-items', 'work-item'].includes(this.router.currentRouteName ?? '');
  }
  picked = () => this.args.onNavigate?.();
  <template>
    <Brand {{on 'click' this.picked}} />
    <LinkTo class='button new-button' @route='new-conversation' {{on 'click' this.picked}}>
      <Icon @icon={{Plus}} @size={{17}} />
      New conversation
    </LinkTo>
    <nav class='primary-nav' aria-label='Workspace'>
      <LinkTo
        @route='conversations'
        @current-when='conversations new-conversation conversation'
        aria-current={{if this.conversationActive 'page'}}
        {{on 'click' this.picked}}
      >
        <Icon @icon={{MessageSquare}} @size={{18}} />
        Conversations
      </LinkTo>
      <LinkTo
        @route='work-items'
        @current-when='work-items work-item'
        aria-current={{if this.workActive 'page'}}
        {{on 'click' this.picked}}
      >
        <Icon @icon={{Layers}} @size={{18}} />
        Work items
        {{#if this.work.data}}
          <span class='nav-count'>{{this.openCount}}</span>
        {{/if}}
      </LinkTo>
    </nav>
    <div class='recent-heading'>RECENT CONVERSATIONS</div>
    <nav class='recent-nav' aria-label='Recent conversations'>
      {{#let this.activeRecentID as |activeID|}}
        {{#each this.recent key='id' as |c|}}
          <LinkTo
            @route='conversation'
            @model={{c.id}}
            @query={{hash work_item_id=''}}
            @current-when={{eq activeID c.id}}
            aria-current={{if (eq activeID c.id) 'location'}}
            {{on 'click' this.picked}}
          >
            <span class='recent-line'></span>
            {{if c.name c.name 'Untitled conversation'}}
          </LinkTo>
        {{else}}
          <p class='sidebar-empty'>Your conversations will appear here.</p>
        {{/each}}
      {{/let}}
    </nav>
    <div class='sidebar-footer'>
      <span
        class='connection-light
          {{if this.conversations.isError "offline" (if this.conversations.isSuccess "online")}}'
      ></span>
      <span>{{if
          this.conversations.isError
          'Briquettes unavailable'
          (if this.conversations.isSuccess 'Connected to Briquettes' 'Connecting to Briquettes')
        }}</span>
      <span class='footer-mark'>BR</span>
    </div>
    {{yield}}
  </template>
}
export default class Workspace extends Component<{ Blocks: { default: [] } }> {
  @service declare router: RouterService;
  readonly signedIn = Boolean(operatorID());
  readonly login = operatorLogin();
  @tracked signingOut = false;
  @tracked logoutError = '';
  logout = async () => {
    if (this.signingOut) return;
    this.signingOut = true;
    this.logoutError = '';
    try {
      await signOut();
    } catch {
      this.logoutError = 'Briquettes could not sign you out. Try again.';
      this.signingOut = false;
    }
  };
  @tracked menu = false;
  open = () => {
    this.menu = true;
  };
  change = (open: boolean) => {
    this.menu = open;
  };
  private navigated = () => {
    this.menu = false;
    const route = this.router.currentRouteName;
    document.title =
      (route === 'work-items' || route === 'work-item'
        ? 'Work items'
        : route === 'new-conversation'
          ? 'New conversation'
          : 'Conversations') + ' · Briquettes';
  };
  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.router.on('routeDidChange', this.navigated);
    registerDestructor(this, () => this.router.off('routeDidChange', this.navigated));
    registerDestructor(this, watchSessionExpiry());
    this.navigated();
  }
  close = () => {
    this.menu = false;
  };
  <template>
    {{#let
      (component
        WorkspaceAccount
        login=this.login
        pending=this.signingOut
        error=this.logoutError
        onSignOut=this.logout
      )
      as |Account|
    }}
      <div class='app-shell'>
        <a href='#main-content' class='skip-link'>Skip to content</a>
        <aside class='sidebar'>
          <NavigationContent>
            {{#if this.signedIn}}<Account />{{/if}}
          </NavigationContent>
        </aside>
        <div class='app-main'>
          <header class='mobile-header'>
            <Brand />
            <button class='icon-button' aria-label='Open navigation' {{on 'click' this.open}}>
              <Icon @icon={{Menu}} @size={{22}} />
            </button>
          </header>
          <main id='main-content' tabindex='-1'>
            {{yield}}
          </main>
        </div>
        <Modal
          @open={{this.menu}}
          @change={{this.change}}
          @title='Workspace navigation'
          @description='Navigate conversations and work items.'
          @navigation={{true}}
        >
          <NavigationContent @onNavigate={{this.close}}>
            {{#if this.signedIn}}<Account @inline={{true}} />{{/if}}
          </NavigationContent>
        </Modal>
      </div>
    {{/let}}
  </template>
}
