import Component from '@glimmer/component';
import { WorkStatus } from '../status';
import { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { modifier } from 'ember-modifier';
import { Menu, MessageSquare, Layers, Plus } from 'lucide';
import Reads from '../services/reads';
import Navigation from '../services/navigation';
import { Brand, Modal, Icon } from './ui';
import { ConversationIndex, NewConversation, ConversationPage } from './conversation-pages';
import { WorkPage, WorkDetail } from './work-pages';

class NavigationContent extends Component {
  @service declare reads: Reads;
  @service declare navigation: Navigation;
  history?: ReturnType<Reads['conversations']>;
  workResource?: ReturnType<Reads['work']>;
  get conversations() {
    return (this.history ??= this.reads.conversations(this));
  }
  get work() {
    return (this.workResource ??= this.reads.work(this));
  }
  get recent() {
    return this.conversations.data?.pages.flatMap((p) => p.items).slice(0, 7) ?? [];
  }
  get openCount() {
    return this.work.data?.items.filter((i) => i.status === WorkStatus.Open.value).length;
  }
  get conversationActive() {
    return this.navigation.pathname.startsWith('/conversations');
  }
  get workActive() {
    return this.navigation.pathname.startsWith('/work-items');
  }
  <template>
    <Brand />
    <a class='button new-button' href='/conversations/new'>
      <Icon @icon={{Plus}} @size={{17}} />
      New conversation
    </a>
    <nav class='primary-nav' aria-label='Workspace'>
      <a
        href='/conversations'
        class={{if this.conversationActive 'active'}}
        aria-current={{if this.conversationActive 'page'}}
      >
        <Icon @icon={{MessageSquare}} @size={{18}} />
        Conversations
      </a>
      <a
        href='/work-items'
        class={{if this.workActive 'active'}}
        aria-current={{if this.workActive 'page'}}
      >
        <Icon @icon={{Layers}} @size={{18}} />
        Work items
        {{#if this.work.data}}
          <span class='nav-count'>{{this.openCount}}</span>
        {{/if}}
      </a>
    </nav>
    <div class='recent-heading'>RECENT CONVERSATIONS</div>
    <nav class='recent-nav' aria-label='Recent conversations'>
      {{#each this.recent key='id' as |c|}}
        <a
          href='/conversations/{{c.id}}'
          class={{if (same this.navigation.pathname c.id) 'active'}}
        >
          <span class='recent-line'></span>
          {{if c.name c.name 'Untitled conversation'}}
        </a>
      {{else}}
        <p class='sidebar-empty'>Your conversations will appear here.</p>
      {{/each}}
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
  </template>
}
const same = (path: string, id: string) => path === '/conversations/' + id;
export default class Workspace extends Component {
  @service declare navigation: Navigation;
  @tracked menu = false;
  get path() {
    return this.navigation.pathname;
  }
  get route() {
    const path = this.path;
    return [
      {
        key: path + '?' + this.navigation.scope,
        conversationIndex: path === '/conversations',
        newConversation: path === '/conversations/new',
        conversation: /^\/conversations\/[^/]+$/.test(path) && path !== '/conversations/new',
        workIndex: path === '/work-items',
        workDetail: /^\/work-items\/[^/]+$/.test(path),
        id: decodeURIComponent(path.split('/')[2] ?? ''),
      },
    ];
  }
  open = () => {
    this.menu = true;
  };
  change = (open: boolean) => {
    this.menu = open;
  };
  navigated = modifier((_element: Element, [path]: [string]) => {
    this.menu = false;
    document.title =
      (path.startsWith('/work-items')
        ? 'Work items'
        : path === '/conversations/new'
          ? 'New conversation'
          : 'Conversations') + ' · Briquettes';
  });
  click = (event: MouseEvent) => {
    this.navigation.click(event);
    if ((event.target as Element).closest('a')) this.menu = false;
  };
  <template>
    <div class='app-shell' {{on 'click' this.click}} {{this.navigated this.path}}>
      <a href='#main-content' class='skip-link'>Skip to content</a>
      <aside class='sidebar'>
        <NavigationContent />
      </aside>
      <div class='app-main'>
        <header class='mobile-header'>
          <Brand />
          <button class='icon-button' aria-label='Open navigation' {{on 'click' this.open}}>
            <Icon @icon={{Menu}} @size={{22}} />
          </button>
        </header>
        <main id='main-content' tabindex='-1'>
          {{#each this.route key='key' as |route|}}
            {{#if route.newConversation}}
              <NewConversation />
            {{else if route.conversationIndex}}
              <ConversationIndex />
            {{else if route.conversation}}
              <ConversationPage
                @id={{route.id}}
                @scope={{this.navigation.scope}}
                @selectedTask={{this.navigation.selectedTask}}
              />
            {{else if route.workIndex}}
              <WorkPage />
            {{else if route.workDetail}}
              <WorkDetail @id={{route.id}} />
            {{else}}
              <div class='empty'>
                <h1>Page not found</h1>
                <a href='/conversations'>Return to conversations</a>
              </div>
            {{/if}}
          {{/each}}
        </main>
      </div>
      <Modal
        @open={{this.menu}}
        @change={{this.change}}
        @title='Workspace navigation'
        @description='Navigate conversations and work items.'
        @navigation={{true}}
      >
        <NavigationContent />
      </Modal>
    </div>
  </template>
}
