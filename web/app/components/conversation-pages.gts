import Component from '@glimmer/component';
import { asInput } from '@ember-joinery/ember/components/input';
import { service } from '@ember/service';
import { hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import RouterService from '@ember/routing/router-service';
import { cached, tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { modifier } from 'ember-modifier';
import { schedule } from '@ember/runloop';
import {
  associateDestroyableChild,
  destroy,
  registerDestructor,
  isDestroying,
} from '@ember/destroyable';
import { MessageSquare, Plus, Search, ChevronRight, Users } from 'lucide';
import Reads, { loadedTasks } from '../services/reads';
import DraftTransfer from '../services/draft-transfer';
import DeliveryService, {
  NEW_CONVERSATION,
  withDeliveries,
  type Delivery,
} from '../services/delivery';
import { TaskObservation } from '../api/events';
import { api, type ConversationDetail } from '../api/client';
import type { components } from '../api/schema';
import { Breadcrumb, Icon, Loading, Failure, Modal, time as formatTime, eq } from './ui';
import Composer, { transferDraft } from './composer';
import Transcript from './transcript';
import QuestionForm from './question-form';
import Team from './team';
import { AgentRole } from '../agent-role';
import { ConnectionState, TaskStatus } from '../status';
import { findUserEntry } from '../transcript-entry';

export class ConversationIndex extends Component {
  @service declare reads: Reads;
  history?: ReturnType<Reads['conversations']>;
  workResource?: ReturnType<Reads['work']>;
  get query() {
    return (this.history ??= this.reads.conversations(this));
  }
  get work() {
    return (this.workResource ??= this.reads.work(this));
  }
  @tracked search = '';
  change = (event: Event) => {
    this.search = (event.target as HTMLInputElement).value;
  };
  get items() {
    return (this.query.data?.pages.flatMap((p) => p.items) ?? [])
      .filter((c) => c.name.toLowerCase().includes(this.search.toLowerCase()))
      .map((c) => ({
        ...c,
        linked: this.work.data?.items.find((i) => i.foreman.session_id === c.id),
      }));
  }
  <template>
    <div class='page index-page'>
      <div class='page-topline'>
        <span class='eyebrow'>YOUR WORKSPACE</span>
        <span class='quiet-label'>Briquettes</span>
      </div>
      <div class='page-heading'>
        <div>
          <h1>Conversations<span class='heading-period'>.</span></h1>
          <p>Direct the foreman. Keep the whole team in view.</p>
        </div>
        <LinkTo class='button primary' @route='new-conversation'>
          <Icon @icon={{Plus}} @size={{17}} />
          New conversation
        </LinkTo>
      </div>
      <div class='index-toolbar'>
        <div class='section-label'>
          <Icon @icon={{MessageSquare}} @size={{16}} />
          Foreman conversations
        </div>
        <label class='search-field'>
          <Icon @icon={{Search}} @size={{16}} />
          <input
            {{asInput name='conversation-search'}}
            aria-label='Search conversations'
            placeholder='Search conversations…'
            value={{this.search}}
            {{on 'input' this.change}}
          />
        </label>
      </div>
      {{#if this.query.isPending}}
        <Loading />
      {{else if this.query.isError}}
        <Failure @retry={{this.query.refetch}} />
      {{else if this.items.length}}
        <div class='conversation-list'>
          {{#each this.items key='id' as |c|}}
            <LinkTo
              class='conversation-row'
              @route='conversation'
              @model={{c.id}}
              @query={{hash work_item_id=''}}
            >
              <span class='conversation-icon'>
                <Icon @icon={{MessageSquare}} @size={{20}} @strokeWidth={{1.5}} />
              </span>
              <span class='conversation-row-main'>
                <strong>{{if c.name c.name 'Untitled conversation'}}</strong>
                <span>
                  {{if c.linked c.linked.title 'Foreman conversation'}}
                  {{#if c.linked}}
                    <span class='repository-inline'>{{c.linked.repository.name}}</span>
                  {{/if}}
                </span>
              </span>
              {{#if c.updated_at}}
                <time datetime={{c.updated_at}}>{{formatTime c.updated_at}}</time>
              {{/if}}
              <Icon @icon={{ChevronRight}} @size={{17}} />
            </LinkTo>
          {{/each}}
        </div>
      {{else}}
        <div class='empty'>
          <div class='empty-icon' aria-hidden='true'>
            <Icon @icon={{MessageSquare}} @size={{32}} />
          </div>
          <h2>{{if this.search 'No matching conversations' 'What are we building?'}}</h2>
          <p>{{if
              this.search
              'Try a different search.'
              'Start with your goal. Your foreman will bring in the right experts and coordinate the work.'
            }}</p>
          {{#unless this.search}}
            <LinkTo class='button primary' @route='new-conversation'>
              <Icon @icon={{Plus}} @size={{17}} />
              Start a conversation
            </LinkTo>
          {{/unless}}
        </div>
      {{/if}}
      {{#if this.query.hasNextPage}}
        <button
          class='button secondary load-more'
          disabled={{this.query.isFetchingNextPage}}
          {{on 'click' this.query.fetchNextPage}}
        >Load more conversations</button>
      {{/if}}
    </div>
  </template>
}
export class NewConversation extends Component {
  @service declare delivery: DeliveryService;
  @service declare router: RouterService;
  @service declare draftTransfer: DraftTransfer;
  @tracked recovery?: Delivery;
  editingMessageID?: string;
  draft = '';
  active = true;
  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    registerDestructor(this, () => {
      this.active = false;
    });
  }
  get local() {
    return this.delivery.deliveries.filter((d) => d.contextID === NEW_CONVERSATION);
  }
  get tasks() {
    return withDeliveries([], this.local);
  }
  get recoverable() {
    return this.delivery.retryable(NEW_CONVERSATION, this.recovery?.messageID)
      ? this.recovery
      : undefined;
  }
  created = (id: string) => {
    const text = transferDraft(NEW_CONVERSATION, id, this.draft);
    this.draftTransfer.carried = { conversationID: id, text };
    if (this.active) void this.router.replaceWith('conversation', id);
  };
  draftChanged = (text: string) => {
    this.draft = text;
  };
  edit = (d: Delivery) => {
    this.recovery = { ...d };
  };
  retry = (d: Delivery) => {
    void this.delivery.retry(d, this.created);
  };
  recovered = () => {
    this.editingMessageID = this.recoverable?.messageID;
    this.recovery = undefined;
  };
  check = () => this.router.transitionTo('conversations');
  send = (text: string) => {
    const promise = this.delivery.send(NEW_CONVERSATION, text, {
      onCreated: this.created,
      retryMessageID: this.editingMessageID,
    });
    this.editingMessageID = undefined;
    this.recovery = undefined;
    return promise;
  };
  <template>
    <div class='conversation-workspace new-conversation-workspace'>
      <section class='conversation-main' aria-label='New conversation workspace'>
        <header class='workspace-header'>
          <Breadcrumb @section='Conversations' @route='conversations' @title='New conversation' />
        </header>
        {{#if this.local.length}}
          <Transcript
            @tasks={{this.tasks}}
            @role={{AgentRole.Foreman.value}}
            @deliveries={{this.local}}
            @edit={{this.edit}}
            @retry={{this.retry}}
            @blocked={{this.delivery.inFlight}}
            @check={{this.check}}
          />
        {{/if}}
        <div class='new-conversation-body {{if this.local.length "has-messages"}}'>
          {{#unless this.local.length}}
            <div class='new-conversation-intro'>
              <span class='eyebrow'>YOUR FOREMAN</span>
              <h1>What are we building?</h1>
              <p>Describe the work. Your foreman will take it from here.</p>
            </div>
          {{/unless}}
          <Composer
            @contextId={{NEW_CONVERSATION}}
            @send={{this.send}}
            @disabled={{this.delivery.inFlight}}
            @draftChanged={{this.draftChanged}}
            @recovery={{this.recoverable}}
            @recovered={{this.recovered}}
          />
        </div>
      </section>
    </div>
  </template>
}
class ConversationSession {
  readonly query;
  itemResource?: ReturnType<Reads['item']>;
  itemKey = '';
  selectedResource?: ReturnType<Reads['task']>;
  selectedKey = '';
  @tracked contextOpen = false;
  @tracked recovery?: Delivery;
  editingMessageID?: string;
  @tracked observation?: TaskObservation;
  observationKey = '';

  constructor(
    reads: Reads,
    readonly id: string,
    readonly scope: string,
  ) {
    this.query = reads.conversation(this, id, scope);
  }
}

export class ConversationPage extends Component<{
  Args: { id: string; scope: string; selectedTask?: string };
}> {
  @service declare reads: Reads;
  @service declare delivery: DeliveryService;
  @service declare router: RouterService;
  @service declare draftTransfer: DraftTransfer;
  private currentSession?: ConversationSession;

  // Keep the view mounted while its scoped reads, observations, and draft actions change owners.
  @cached
  get session() {
    if (this.currentSession) destroy(this.currentSession);
    const session = new ConversationSession(this.reads, this.args.id, this.args.scope);
    associateDestroyableChild(this, session);
    return (this.currentSession = session);
  }
  get query() {
    return this.session.query;
  }
  get detail(): ConversationDetail | undefined {
    return (
      this.query.data?.pages[0] ??
      (this.local.length
        ? {
            id: this.args.id,
            name: this.local[0]!.creation?.name ?? 'New conversation',
            role: AgentRole.Foreman.value,
            tasks: [],
          }
        : undefined)
    );
  }
  get selected() {
    const session = this.session;
    const key = this.args.selectedTask ?? '';
    if (key !== session.selectedKey || !session.selectedResource) {
      if (session.selectedResource) destroy(session.selectedResource);
      session.selectedKey = key;
      session.selectedResource = this.reads.task(session, session.id, key, session.scope);
    }
    return session.selectedResource;
  }
  get itemQuery() {
    const session = this.session;
    const id = this.detail?.work_item_id ?? '';
    if (!session.itemResource || id !== session.itemKey) {
      if (session.itemResource) destroy(session.itemResource);
      session.itemKey = id;
      session.itemResource = this.reads.item(session, id);
    }
    return session.itemResource;
  }
  get item() {
    return this.itemQuery.data;
  }
  get role() {
    return this.detail?.role ?? AgentRole.Foreman.value;
  }
  get isForeman() {
    return this.role === AgentRole.Foreman.value;
  }
  get roleName() {
    return AgentRole.displayName(this.role);
  }
  get title() {
    return this.isForeman
      ? this.detail?.name || 'Untitled conversation'
      : `${this.roleName} conversation`;
  }
  get canonicalTasks() {
    const tasks = loadedTasks(this.query.data?.pages);
    if (this.selected.data) {
      const index = tasks.findIndex((t) => t.id === this.selected.data?.id);
      if (index >= 0) tasks[index] = this.selected.data;
      else tasks.push(this.selected.data);
    }
    return tasks;
  }
  get local() {
    return this.delivery.deliveries.filter((d) => d.contextID === this.args.id);
  }
  get tasks() {
    return withDeliveries(this.canonicalTasks, this.local);
  }
  get waiting() {
    return [...this.tasks].reverse().find((t) => TaskStatus.valueFor(t.status)?.waiting);
  }
  get busy() {
    return (
      !this.query.data ||
      this.delivery.inFlight ||
      !!this.detail?.active_incomplete ||
      this.tasks.some((t) => TaskStatus.valueFor(t.status)?.running)
    );
  }
  get blocked() {
    return this.busy || !!this.waiting?.question || !!this.waiting?.input_unsupported;
  }
  observe = modifier((_element: Element, [session, fingerprint]: [ConversationSession, string]) => {
    // Read the argument before scheduling: modifier arguments are lazily tracked.
    void fingerprint;
    schedule('afterRender', () => {
      if (isDestroying(session)) return;
      this.delivery.observe(session.id, this.canonicalTasks);
      const taskIds = this.tasks
        .filter((t) => TaskStatus.valueFor(t.status)?.running)
        .map((t) => t.id)
        .sort();
      const key = JSON.stringify(taskIds);
      if (key !== session.observationKey || !session.observation) {
        if (session.observation) destroy(session.observation);
        session.observationKey = key;
        session.observation = new TaskObservation(session, this.reads, session.id, taskIds);
      }
    });
  });
  get observationFingerprint() {
    return JSON.stringify([this.canonicalTasks, this.local]);
  }
  get connection() {
    return this.session.observation?.state ?? ConnectionState.Synced;
  }
  get subtitle() {
    return (
      this.connection.subtitle ??
      (this.busy
        ? 'Connecting to agent updates'
        : this.isForeman
          ? 'Your point of contact'
          : 'Connected expert')
    );
  }
  get recoverable() {
    const { id, recovery } = this.session;
    const delivery = this.delivery.retryable(id, recovery?.messageID);
    if (!delivery || this.canonicalTasks.some((t) => findUserEntry(t.entries, delivery.messageID)))
      return undefined;
    return recovery;
  }
  get initialDraft() {
    const carried = this.draftTransfer.carried;
    return carried?.conversationID === this.args.id ? carried.text : '';
  }
  openContext = () => {
    this.session.contextOpen = true;
  };
  changeContext = (open: boolean) => {
    this.session.contextOpen = open;
  };
  edit = (d: Delivery) => {
    this.session.recovery = { ...d };
  };
  retry = (d: Delivery) => {
    void this.delivery.retry(d);
  };
  recovered = () => {
    this.session.editingMessageID = this.recoverable?.messageID;
    this.session.recovery = undefined;
  };
  send = async (text: string) => {
    const session = this.session;
    const promise = this.delivery.send(session.id, text, {
      workHint: session.scope,
      targetTaskID: this.waiting?.id,
      retryMessageID: session.editingMessageID,
    });
    session.editingMessageID = undefined;
    session.recovery = undefined;
    void this.router.replaceWith('conversation', session.id, {
      queryParams: { work_item_id: session.scope },
    });
    await promise;
  };
  answer = async (value: components['schemas']['QuestionAnswer']) => {
    const session = this.session;
    const waiting = this.waiting;
    if (!waiting?.question) return;
    const text = waiting.question.questions
      .map((question, index) => question.text + ': ' + value.answers[index]!.join(', '))
      .join('\n');
    const task = await api.send(session.id, {
      messageId: crypto.randomUUID(),
      taskId: waiting.id,
      text,
      answer: value,
    });
    this.reads.recordTaskAcceptance(task, session.scope, { cacheDetail: true });
    if (!isDestroying(session))
      await this.router.replaceWith('conversation', session.id, {
        queryParams: { work_item_id: session.scope },
      });
    void this.reads.refreshConversation(session.id);
  };
  <template>
    {{#if this.query.isPending}}
      {{#unless this.local.length}}
        <Loading @label='Loading conversation' />
      {{/unless}}
    {{/if}}
    {{#if this.detail}}
      <div class='conversation-workspace' {{this.observe this.session this.observationFingerprint}}>
        <section class='conversation-main' aria-label='Conversation workspace'>
          <header class='workspace-header'>
            <Breadcrumb @section='Conversations' @route='conversations' @title={{this.roleName}} />
            <div class='workspace-title-row'>
              <h1>{{this.title}}</h1>
              <button
                class='icon-button context-toggle'
                aria-label='Show connected team'
                {{on 'click' this.openContext}}
              >
                <Icon @icon={{Users}} @size={{20}} />
              </button>
            </div>
            <div class='workspace-subtitle'>
              <span
                class='live-indicator {{if (eq this.connection ConnectionState.Live) "live"}}'
              ></span>
              <span>{{this.subtitle}}</span>
              {{#if this.detail.work_item_id}}
                <LinkTo @route='work-item' @model={{this.detail.work_item_id}}>
                  View work
                  <Icon @icon={{ChevronRight}} @size={{13}} />
                </LinkTo>
              {{/if}}
            </div>
          </header>
          {{#if this.detail.active_incomplete}}
            <p class='inline-warning'>There are more active requests than this view can load. New
              messages are paused until the active work is resolved.</p>
          {{/if}}
          {{#if this.query.isError}}
            <p role='status' class='inline-warning'>Updates are unavailable. Showing the last loaded
              conversation.</p>
          {{/if}}
          {{#if this.query.hasNextPage}}
            <button
              class='button text-button history-button'
              disabled={{this.query.isFetchingNextPage}}
              {{on 'click' this.query.fetchNextPage}}
            >Load more turns</button>
          {{/if}}
          {{#each (one this.session) key='@identity' as |session|}}
            {{#if this.tasks.length}}
              <Transcript
                @tasks={{this.tasks}}
                @role={{this.role}}
                @focusTask={{@selectedTask}}
                @deliveries={{this.local}}
                @edit={{this.edit}}
                @retry={{this.retry}}
                @check={{this.query.refetch}}
                @blocked={{this.blocked}}
                @checking={{this.query.isFetching}}
              />
            {{else}}
              <div class='empty'>
                <div class='empty-icon' aria-hidden='true'>
                  <span class='foreman-emblem'>F</span>
                </div>
                <h2>Your foreman is ready</h2>
                <p>Describe what you want to accomplish. Start with a question, an idea, or a
                  concrete message.</p>
              </div>
            {{/if}}
            {{#if this.isForeman}}
              <div class='sr-only' role='status'>{{if
                  this.waiting
                  'The foreman is waiting for your input.'
                  (if this.busy 'The foreman is working.')
                }}</div>
              {{#if this.waiting}}
                <div class='waiting-banner'>{{if
                    (eq this.waiting.status TaskStatus.AuthRequired.value)
                    'The foreman needs authentication. Review its message before continuing.'
                    'The foreman is waiting for your input.'
                  }}</div>
              {{/if}}
              {{#if this.waiting.question}}
                {{#each (one this.waiting.question) key='id' as |request|}}
                  <QuestionForm
                    @request={{request}}
                    @answer={{this.answer}}
                    @disabled={{this.busy}}
                  />
                {{/each}}
              {{else if this.waiting.input_unsupported}}
                <div class='inline-warning'>This message needs an input action that this workspace
                  cannot perform. Review its message in your agent’s input/approval surface.</div>
              {{else}}
                <Composer
                  @contextId={{session.id}}
                  @focus={{if @selectedTask false true}}
                  @send={{this.send}}
                  @disabled={{this.busy}}
                  @initialDraft={{this.initialDraft}}
                  @recovery={{this.recoverable}}
                  @recovered={{this.recovered}}
                />
              {{/if}}
            {{else}}
              <div class='readonly-footer'>
                <span>Read-only expert conversation</span>
                {{#if this.item}}
                  <LinkTo
                    class='button secondary'
                    @route='conversation'
                    @model={{this.item.foreman.session_id}}
                    @query={{hash work_item_id=''}}
                  >
                    Return to foreman
                    <Icon @icon={{ChevronRight}} @size={{15}} />
                  </LinkTo>
                {{/if}}
              </div>
            {{/if}}
          {{/each}}
        </section>
        <aside class='context-panel' aria-label='Connected team and work'>
          {{#if this.itemQuery.isError}}
            <Failure @message='Work context unavailable' @retry={{this.itemQuery.refetch}} />
          {{else}}
            <Team @item={{this.item}} @foremanID={{if this.isForeman @id}} @selected={{@id}} />
          {{/if}}
        </aside>
        <Modal
          @open={{this.session.contextOpen}}
          @change={{this.changeContext}}
          @title='Connected team'
          @description='Inspect related conversations and the work they belong to.'
        >
          <Team @item={{this.item}} @foremanID={{if this.isForeman @id}} @selected={{@id}} />
        </Modal>
      </div>
    {{else if this.query.isError}}
      <Failure @message='This conversation could not be loaded' @retry={{this.query.refetch}} />
    {{/if}}
  </template>
}
const one = <T,>(value: T) => [value];
