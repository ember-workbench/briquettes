import Component from '@glimmer/component';
import { service } from '@ember/service';
import { array } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import RouterService from '@ember/routing/router-service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { isDestroying } from '@ember/destroyable';
import type ConversationSession from '../conversation-session';
import type Reads from '../services/reads';
import DeliveryService, { type Delivery } from '../services/delivery';
import { api, ApiError, type ConversationDetail } from '../api/client';
import type { components } from '../api/schema';
import { Loading, Failure, time as formatTime, eq } from './ui';
import {
  ConversationContext,
  ConversationHeader,
  ConversationHistoryControls,
  ConversationResponse,
} from './conversation-controls';
import Transcript from './transcript';
import { agentAppearance } from '../agent-appearance';
import { ConnectionState, TaskStatus } from '../status';
import { findUserEntry } from '../transcript-entry';
import { foremanContext } from './work-item-team';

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
  get showLoading() {
    return this.query.isPending && !this.session.local.length;
  }
  get foremanRoute(): [string, string] | undefined {
    const item = this.item;
    const context = foremanContext(item);
    return item && context ? [item.id, context] : undefined;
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
    {{#if this.showLoading}}
      <Loading @label='Loading conversation' />
    {{/if}}
    {{#if this.detail}}
      <div class='conversation-workspace'>
        <section class='conversation-main' aria-label='Conversation workspace'>
          <ConversationHeader
            @agentLabel={{this.agentLabel}}
            @title={{this.title}}
            @subtitle={{this.subtitle}}
            @live={{eq this.session.connection ConnectionState.Live}}
            @workItemID={{this.detail.work_item_id}}
            @openContext={{this.openContext}}
          />
          <ConversationHistoryControls
            @activeIncomplete={{this.detail.active_incomplete}}
            @updatesUnavailable={{this.query.isError}}
            @hasMore={{this.query.hasNextPage}}
            @loadingMore={{this.query.isFetchingNextPage}}
            @loadMore={{this.query.fetchNextPage}}
          />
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
            <ConversationResponse
              @isForeman={{this.isForeman}}
              @busy={{this.busy}}
              @waiting={{this.waiting}}
              @conversationID={{session.id}}
              @focusComposer={{if session.selectedTask false true}}
              @send={{this.send}}
              @answer={{this.answer}}
              @recovery={{this.recoverable}}
              @recovered={{this.recovered}}
              @foremanRoute={{this.foremanRoute}}
            />
          {{/each}}
        </section>
        <ConversationContext
          @item={{this.item}}
          @conversationID={{this.session.id}}
          @unavailable={{this.session.item.isError}}
          @retry={{this.session.item.refetch}}
          @open={{this.session.contextOpen}}
          @change={{this.changeContext}}
        />
      </div>
    {{else if this.query.isError}}
      <Failure @message='This conversation could not be loaded' @retry={{this.query.refetch}} />
    {{/if}}
  </template>
}
