import Component from '@glimmer/component';
import type Owner from '@ember/owner';
import { WorkStatus } from '../status';
import type { ComponentLike } from '@glint/template';
import { Head as VeneerHead, type HeadSignature, type VeneerService } from '@veneer-ts/ember';
import { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { modifier } from 'ember-modifier';
import { session } from '@ember-joinery/auth/session';
import type { SessionState } from '@ember-joinery/auth/adapter';
import { LinkTo } from '@ember/routing';
import type RouterService from '@ember/routing/router-service';
import { registerDestructor } from '@ember/destroyable';
import { Menu, Layers, Plus, Bot, Users, GitBranch } from 'lucide';
import type Reads from '../services/reads';
import { Brand, Modal, Icon, eq } from './ui';
import AppearanceControl from './appearance-control';
import WorkspaceAccount from './workspace-account';
import {
  resumeSignIn,
  showSignIn,
  userID,
  userLogin,
  watchSessionExpiry,
  workspaceAdapter,
} from '../api/session';

// Veneer exposes the signature separately from its custom component manager.
const Head = VeneerHead as unknown as ComponentLike<HeadSignature>;

const sectionTitles: Record<string, string> = {
  team: 'Teams',
  teams: 'Teams',
  repositories: 'Repositories',
  agent: 'Agents',
  agents: 'Agents',
  'work-items': 'Work items',
  'work-item.index': 'Work items',
  'new-work-item': 'New work item',
};

type NavigationArgs = { onNavigate?: () => void };

const watchBrowserSession = modifier((_, [hasPageState]: [boolean]) =>
  watchSessionExpiry(hasPageState),
);

class NavigationContent extends Component<{ Args: NavigationArgs; Blocks: { default: [] } }> {
  @service declare reads: Reads;
  @service declare router: RouterService;
  readonly work;
  constructor(owner: Owner, args: NavigationArgs) {
    super(owner, args);
    this.work = this.reads.work(this);
  }
  get recent() {
    return this.work.data?.items.slice(0, 7) ?? [];
  }
  get activeRecentID() {
    return this.router.currentRoute?.find((route) => route.name === 'work-item')?.params?.id;
  }
  get openCount() {
    return this.work.data?.items.filter((i) => i.status === WorkStatus.Open.value).length;
  }
  get workActive() {
    return !!this.router.currentRoute?.find((route) =>
      ['work-item', 'work-items', 'new-work-item'].includes(route.name),
    );
  }
  picked = (event: MouseEvent) => {
    const { onNavigate } = this.args;
    if (onNavigate) {
      setTimeout(() => {
        if (event.defaultPrevented) {
          onNavigate();
        }
      }, 0);
    }
  };
  <template>
    <Brand {{on 'click' this.picked}} />
    <LinkTo class='button new-button' @route='new-work-item' {{on 'click' this.picked}}>
      <Icon @icon={{Plus}} @size={{17}} />
      New work item
    </LinkTo>
    <nav class='primary-nav' aria-label='Workspace'>
      <LinkTo
        @route='work-items'
        @current-when='work-items work-item new-work-item'
        aria-current={{if this.workActive 'page'}}
        {{on 'click' this.picked}}
      >
        <Icon @icon={{Layers}} @size={{18}} />
        Work items
        {{#if this.work.data}}
          <span class='nav-count'>{{this.openCount}}</span>
        {{/if}}
      </LinkTo>
      <LinkTo @route='agents' @current-when='agents agent' {{on 'click' this.picked}}><Icon
          @icon={{Bot}}
          @size={{18}}
        />
        Agents</LinkTo>
      <LinkTo @route='teams' @current-when='teams team' {{on 'click' this.picked}}><Icon
          @icon={{Users}}
          @size={{18}}
        />Teams</LinkTo>
      <LinkTo @route='repositories' {{on 'click' this.picked}}><Icon
          @icon={{GitBranch}}
          @size={{18}}
        />Repositories</LinkTo>
    </nav>
    <div class='recent-heading'>RECENT WORK ITEMS</div>
    <nav class='recent-nav' aria-label='Recent work items'>
      {{#let this.activeRecentID as |activeID|}}
        {{#each this.recent key='id' as |c|}}
          <LinkTo
            @route='work-item'
            @model={{c.id}}
            @current-when={{eq activeID c.id}}
            aria-current={{if (eq activeID c.id) 'location'}}
            {{on 'click' this.picked}}
          >
            <span class='recent-line'></span>
            {{c.title}}
          </LinkTo>
        {{else}}
          <p class='sidebar-empty'>Your work items will appear here.</p>
        {{/each}}
      {{/let}}
    </nav>
    <div class='sidebar-footer'>
      <span
        class='connection-light {{if this.work.isError "offline" (if this.work.data "online")}}'
      ></span>
      <span>{{if
          this.work.isError
          'Briquettes unavailable'
          (if this.work.data 'Connected to Briquettes' 'Connecting to Briquettes')
        }}</span>
      <AppearanceControl />
    </div>
    {{yield}}
  </template>
}
export default class Workspace extends Component<{ Blocks: { default: [] } }> {
  @service declare router: RouterService;
  @service declare veneer: VeneerService;
  get hasPageState() {
    return this.veneer.url !== undefined;
  }
  readonly auth = session(this);
  get signedIn() {
    return this.auth.isSignedIn || (this.auth.state.status === 'unknown' && Boolean(userID()));
  }
  get login() {
    return this.auth.user?.name ?? userLogin();
  }
  redirectWhenSignedOut = modifier((_, [status, signingOut]: [SessionState['status'], boolean]) => {
    if (status === 'signed-out' && !signingOut) {
      void resumeSignIn();
    }
  });
  @tracked signingOut = false;
  @tracked logoutError = '';
  logout = async () => {
    if (this.signingOut) {
      return;
    }
    this.signingOut = true;
    this.logoutError = '';
    try {
      await this.auth.signOut();
      showSignIn();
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
  get title() {
    const section = sectionTitles[this.router.currentRouteName ?? ''] ?? 'Conversations';
    return `${section} · Briquettes`;
  }
  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    if (userID()) {
      this.auth.configure(workspaceAdapter(this.hasPageState));
    }
    this.router.on('routeDidChange', this.close);
    registerDestructor(this, () => this.router.off('routeDidChange', this.close));
  }
  close = () => {
    this.menu = false;
  };
  <template>
    <Head @title={{this.title}} />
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
      <div
        class='app-shell'
        {{watchBrowserSession this.hasPageState}}
        {{this.redirectWhenSignedOut this.auth.state.status this.signingOut}}
      >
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
