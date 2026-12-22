import Component from '@glimmer/component';
import { service } from '@ember/service';
import { array } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import RouterService from '@ember/routing/router-service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { isDestroying } from '@ember/destroyable';
import { ChevronRight, Users } from 'lucide';
import { Form, pojoAdapter, type ErrorMap, type SaveContext } from '@ember-formwright/ember';
import type ConversationSession from '../conversation-session';
import type Reads from '../services/reads';
import DeliveryService, { type Delivery } from '../services/delivery';
import { api, ApiError, type ConversationDetail } from '../api/client';
import type { components } from '../api/schema';
import { Breadcrumb, Icon, Loading, Failure, Modal, time as formatTime, eq } from './ui';
import Composer from './composer';
import Transcript from './transcript';
import QuestionForm from './question-form';
import Team from './team';
import { agentAppearance } from '../agent-appearance';
import { ConnectionState, RepositoryAvailability, TaskStatus } from '../status';
import { findUserEntry } from '../transcript-entry';

const WORK_TITLE_LIMIT = 16 * 1024;
const WORK_DESCRIPTION_LIMIT = 1024 * 1024;
type WorkDraft = { repository: string | null; title: string; description: string };
type RepositoryOption = components['schemas']['RepositoryOption'];
type TeamOption = components['schemas']['Team'];
const repositoryProblem = (repository: RepositoryOption, teams: TeamOption[]) => {
  const availability = RepositoryAvailability.forRepository(repository);
  if (availability !== RepositoryAvailability.Available) return availability.label;
  if (!repository.team_id) return 'Assign an Agent team';
  const team = teams.find((t) => t.id === repository.team_id);
  if (!team || team.archived || team.feedback.some((f) => f.error))
    return 'Agent team needs attention';
  if (!repository.sandbox_template) return 'Assign a sandbox template';
  if (repository.sandbox_template.archived) return 'Select a new sandbox template';
  return '';
};

export class NewWorkItem extends Component {
  @service declare delivery: DeliveryService;
  @service declare router: RouterService;
  @service declare reads: Reads;
  @tracked repositories?: RepositoryOption[];
  @tracked teams: TeamOption[] = [];
  @tracked draft: WorkDraft = { repository: null, title: '', description: '' };
  @tracked error = '';
  readonly titleLimit = WORK_TITLE_LIMIT;
  readonly descriptionLimit = WORK_DESCRIPTION_LIMIT;
  readonly adapter = {
    ...pojoAdapter,
    errorsFor: (_draft: WorkDraft, path: string) => (path === '' && this.error ? [this.error] : []),
  };
  get repositoryOptions() {
    return (this.repositories ?? []).map((repository) => {
      const problem = repositoryProblem(repository, this.teams);
      const team = repository.team_name ? ` — ${repository.team_name}` : '';
      return {
        id: repository.id,
        label: repository.name + team + (problem ? ` (${problem})` : ''),
        disabled: !!problem,
      };
    });
  }

  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    void this.loadRepositories();
  }

  loadRepositories = async () => {
    this.error = '';
    try {
      const [repositories, teams] = await Promise.all([api.repositories(), api.teams()]);
      this.teams = teams.teams;
      this.repositories = repositories.repositories;
      const eligible = this.repositoryOptions.filter((r) => !r.disabled);
      if (eligible.length === 1) this.draft = { ...this.draft, repository: eligible[0]!.id };
    } catch {
      this.error = 'Repositories could not be loaded.';
    }
  };

  validate = (draft: WorkDraft): ErrorMap<WorkDraft> => {
    const errors: ErrorMap<WorkDraft> = {};
    const encoder = new TextEncoder();
    if (!draft.repository) errors.repository = ['Select a repository.'];
    else if (!this.repositoryOptions.some((r) => r.id === draft.repository && !r.disabled))
      errors.repository = ['Select an eligible repository.'];
    if (!draft.title.trim()) errors.title = ['Enter a title.'];
    else if (encoder.encode(draft.title).length > WORK_TITLE_LIMIT)
      errors.title = ['The title is too long.'];
    if (!draft.description.trim()) errors.description = ['Enter a description.'];
    else if (encoder.encode(draft.description).length > WORK_DESCRIPTION_LIMIT)
      errors.description = ['The description is too long.'];
    return errors;
  };
  clearError = () => {
    this.error = '';
  };
  failed = (error: unknown) => {
    this.error =
      error instanceof Error ? error.message : 'Work item creation could not be confirmed.';
  };
  create = async ({ repository, title, description }: WorkDraft, save: SaveContext) => {
    if (!repository) return;
    this.clearError();
    const item = await api.createWork({
      request_id: save.idempotencyKey,
      repository,
      title,
      description,
    });
    void this.reads.refreshWorkItem(item.id);
    const context = item.foreman.session_id;
    const send = this.delivery.send(context, description, { workItemID: item.id });
    if (!this.isDestroying)
      await this.router.replaceWith('work-item.conversation', item.id, context);
    await send;
  };

  <template>
    <div class='conversation-workspace'>
      <section class='conversation-main' aria-label='New work item workspace'>
        <header class='workspace-header'>
          <Breadcrumb @section='Work items' @route='work-items' @title='New work item' />
        </header>
        <div class='new-work-item-body'>
          <Form
            class='work-creation-form'
            @name='new-work-item'
            @model={{this.draft}}
            @adapter={{this.adapter}}
            @validator={{this.validate}}
            @onSubmit={{this.create}}
            @failedSubmit={{this.failed}}
            @onChange={{this.clearError}}
            @resetOnDestroy={{false}}
            as |f|
          >
            <h1>New work item</h1>
            <f.Errors class='form-errors' role='alert' />
            {{#if this.repositories}}
              {{#unless this.repositories.length}}<p>No repositories found.
                  <LinkTo @route='repositories'>Open Repositories</LinkTo>.</p>{{/unless}}
              <f.Field
                @for='repository'
                @control='select'
                @label='Repository'
                @options={{this.repositoryOptions}}
                @storeKey={{true}}
                @placeholder='Choose a repository'
                @required={{true}}
              />
              <f.Field
                @for='title'
                @label='Title'
                @required={{true}}
                @maxLength={{this.titleLimit}}
              />
              <f.Field
                @for='description'
                @control='textarea'
                @label='Description'
                @required={{true}}
                @maxLength={{this.descriptionLimit}}
              />
              <button class='button primary' type='submit' disabled={{f.state.isSubmitting}}>
                {{if f.state.isSubmitting 'Creating work item…' 'Create work item'}}
              </button>
            {{else if this.error}}
              <button
                class='button secondary'
                type='button'
                {{on 'click' this.loadRepositories}}
              >Retry</button>
            {{else}}
              <Loading @label='Loading repositories' />
            {{/if}}
          </Form>
        </div>
      </section>
    </div>
  </template>
}
export class ConversationPage extends Component<{
  Args: { session: ConversationSession };
}> {
  @service declare reads: Reads;
  @service declare delivery: DeliveryService;
  @service declare router: RouterService;
  get session() {
    return this.args.session;
  }
  get query() {
    return this.session.query;
  }
  get detail(): ConversationDetail | undefined {
    const error = this.query.error;
    if (error instanceof ApiError && (error.status === 403 || error.status === 404))
      return undefined;
    return (
      this.query.data?.pages[0] ??
      (this.session.local.length
        ? {
            id: this.session.id,
            name: this.session.item?.data?.title ?? 'Foreman',
            expert_id: this.item?.foreman.expert_id ?? '',
            is_foreman: this.item?.foreman.session_id === this.session.id,
            tasks: [],
          }
        : undefined)
    );
  }
  get item() {
    return this.session.item?.data;
  }
  get expertID() {
    return this.detail?.expert_id ?? '';
  }
  get isForeman() {
    return this.detail?.is_foreman ?? false;
  }
  get agentLabel() {
    return agentAppearance(this.expertID, this.isForeman).label;
  }
  get title() {
    return this.isForeman
      ? this.item?.title || 'Foreman conversation'
      : `${this.agentLabel} conversation`;
  }
  get waiting() {
    return this.session.tasks.findLast((t) => TaskStatus.valueFor(t.status)?.waiting);
  }
  get busy() {
    return (
      !this.query.data ||
      this.delivery.inFlight ||
      !!this.detail?.active_incomplete ||
      this.session.tasks.some((t) => TaskStatus.valueFor(t.status)?.running)
    );
  }
  get blocked() {
    return this.busy || !!this.waiting?.question || !!this.waiting?.input_unsupported;
  }
  get subtitle() {
    return (
      this.session.connection.subtitle ??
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
    if (
      !delivery ||
      this.session.canonicalTasks.some((t) => findUserEntry(t.entries, delivery.messageID))
    )
      return undefined;
    return recovery;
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
  private openConversation(session: ConversationSession) {
    return this.router.replaceWith('work-item.conversation', session.workItemID, session.id);
  }
  send = async (text: string) => {
    const session = this.session;
    const promise = this.delivery.send(session.id, text, {
      workItemID: session.workItemID,
      targetTaskID: this.waiting?.id,
      retryMessageID: session.editingMessageID,
    });
    session.editingMessageID = undefined;
    session.recovery = undefined;
    void this.openConversation(session);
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
    this.reads.recordTaskAcceptance(task, session.workItemID, { cacheDetail: true });
    if (!isDestroying(session)) await this.openConversation(session);
    void this.reads.refreshConversation(session.id);
  };
  <template>
    {{#if this.query.isPending}}
      {{#unless this.session.local.length}}
        <Loading @label='Loading conversation' />
      {{/unless}}
    {{/if}}
    {{#if this.detail}}
      <div class='conversation-workspace'>
        <section class='conversation-main' aria-label='Conversation workspace'>
          <header class='workspace-header'>
            <Breadcrumb @section='Work items' @route='work-items' @title={{this.agentLabel}} />
            <div class='workspace-title-row'>
              <h1>{{this.title}}</h1>
              <button
                class='icon-button context-toggle'
                aria-label='Show team'
                {{on 'click' this.openContext}}
              >
                <Icon @icon={{Users}} @size={{20}} />
              </button>
            </div>
            <div class='workspace-subtitle'>
              <span
                class='live-indicator
                  {{if (eq this.session.connection ConnectionState.Live) "live"}}'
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
          {{#each (array this.session) as |session|}}
            {{#if session.tasks.length}}
              <Transcript
                @tasks={{session.tasks}}
                @expertID={{this.expertID}}
                @isForeman={{this.isForeman}}
                @focusTask={{session.selectedTask}}
                @deliveries={{session.local}}
                @edit={{this.edit}}
                @retry={{this.retry}}
                @check={{this.query.refetch}}
                @blocked={{this.blocked}}
                @checking={{this.query.isFetching}}
              />
            {{else if this.isForeman}}
              <div class='empty'>
                <div class='empty-icon' aria-hidden='true'>
                  <span class='foreman-emblem'>F</span>
                </div>
                <h2>Your foreman is ready</h2>
                <p>Describe what you want to accomplish. Start with a question, an idea, or a
                  concrete message.</p>
              </div>
            {{else}}
              <div class='empty'>
                <h2>No messages yet</h2>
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
                {{#each (array this.waiting.question) key='id' as |request|}}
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
                  @focus={{if session.selectedTask false true}}
                  @send={{this.send}}
                  @disabled={{this.busy}}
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
                    @route='work-item.conversation'
                    @models={{array this.item.id this.item.foreman.session_id}}
                  >
                    Return to foreman
                    <Icon @icon={{ChevronRight}} @size={{15}} />
                  </LinkTo>
                {{/if}}
              </div>
            {{/if}}
          {{/each}}
        </section>
        <aside class='context-panel' aria-label='Team and work'>
          {{#if this.session.item.isError}}
            <Failure @message='Work context unavailable' @retry={{this.session.item.refetch}} />
          {{else}}
            <Team @item={{this.item}} @selected={{this.session.id}} />
          {{/if}}
        </aside>
        <Modal
          @open={{this.session.contextOpen}}
          @change={{this.changeContext}}
          @title='Team'
          @description='Inspect related conversations and the work they belong to.'
        >
          <Team @item={{this.item}} @selected={{this.session.id}} />
        </Modal>
      </div>
    {{else if this.query.isError}}
      <Failure @message='This conversation could not be loaded' @retry={{this.query.refetch}} />
    {{/if}}
  </template>
}
