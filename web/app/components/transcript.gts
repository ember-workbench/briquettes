import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import { cached, tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { fn } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import { modifier } from 'ember-modifier';
import { cancel, schedule } from '@ember/runloop';
import {
  MessageScrollerProvider,
  type MessageScrollerState,
} from '@ember-joinery/primitives/message-scroller';
import { Icon, Status, Markdown, CopyText, time as formatTime, eq } from './ui';
import type { TaskView } from '../api/client';
import type { Delivery } from '../services/delivery';
import ToolActivity from './tool-activity';
import {
  TranscriptKind,
  TranscriptRole,
  groupTranscriptEntries,
  transcriptMessageContent,
  type TranscriptEntry,
} from '../transcript-entry';
import { DeliveryState, TaskStatus, taskStatus } from '../status';
import { readTimestamp } from '../api/timestamp';
import { agentAppearance } from '../agent-appearance';
const TOOL_EXPANSION_KEY = 'briquettes:tools-expanded';
const LIVE_EDGE_DISTANCE = 80;
const EAGER_TAIL_TURNS = 8;
function savedExpansion() {
  try {
    return localStorage.getItem(TOOL_EXPANSION_KEY) === 'true';
  } catch {
    return false;
  }
}

function messageState(
  speaker: TranscriptRole,
  delivery: Delivery | undefined,
  { last, status }: { last: boolean; status: ReturnType<typeof taskStatus> },
) {
  const pending = delivery?.state === DeliveryState.Sent ? undefined : delivery;
  const pendingState = pending?.state;
  return {
    showState: speaker !== TranscriptRole.Agent || last,
    state: pendingState ?? (last && status !== TaskStatus.Unspecified ? status : undefined),
    pending: pendingState === DeliveryState.Sending ? undefined : pending,
  };
}

type Turn = Transcript['turns'][number];
type MessageGroup = Turn['groups'][number];

const TranscriptTurnNotice: TOC<{
  Args: {
    task: Pick<Turn, 'content_error' | 'content_truncated' | 'partial' | 'id'>;
  };
}> = <template>
  {{#if @task.content_error}}
    <p class='inline-warning'>{{@task.content_error}}</p>
  {{/if}}
  {{#if @task.content_truncated}}
    <p class='history-limit-note'>
      {{#if @task.partial}}This message exceeds the display limit. A partial transcript is shown.{{else}}This
        turn is shortened.
        <LinkTo @route='work-item.conversation.turn' @model={{@task.id}}>Read this turn</LinkTo>
      {{/if}}
    </p>
  {{/if}}
</template>;

const TranscriptByline: TOC<{
  Args: {
    group: MessageGroup;
  };
}> = <template>
  <div class='transcript-entry speaker-heading'>
    <div class='message-avatar avatar-{{@group.avatar}}' aria-hidden='true'>
      {{#if @group.avatarIcon}}
        <Icon @icon={{@group.avatarIcon}} @size={{15}} />
      {{else}}{{@group.initial}}{{/if}}
    </div>
    <div class='message-content'>
      <div class='message-byline'>
        <strong>{{@group.sender}}</strong>
        {{#if @group.agent}}
          <span class='agent-label'>AGENT</span>
        {{/if}}
        {{#if @group.date}}
          <time datetime={{@group.date}}>{{formatTime @group.date}}</time>
        {{/if}}
        {{#if @group.text}}
          <CopyText @text={{@group.text}} />
        {{/if}}
      </div>
    </div>
  </div>
</template>;

const TranscriptMessage: TOC<{
  Args: {
    group: MessageGroup;
    toolOpen: (key: string) => boolean;
    changeTool: (key: string, open: boolean) => void;
    blocked?: boolean;
    checking?: boolean;
    edit: (delivery: Delivery) => void;
    retry: (delivery: Delivery) => void;
    check: () => unknown;
  };
}> = <template>
  <article class='speaker-entry entry-{{@group.entryStyle}}' aria-label='{{@group.sender}} message'>
    <TranscriptByline @group={{@group}} />
    {{#each @group.entries key='id' as |entry|}}
      {{#if entry.tool}}
        <ToolActivity
          @entry={{entry}}
          @open={{@toolOpen entry.key}}
          @change={{fn @changeTool entry.key}}
        />
      {{else}}
        <Markdown @text={{entry.text}} @class='message-text markdown' />
      {{/if}}
    {{/each}}
  </article>
  {{#if @group.showState}}
    <div class='turn-state'>
      <span class='turn-line'></span>
      {{#if @group.state}}
        <span role='status' aria-live='polite' aria-atomic='true'>
          <Status @value={{@group.state}} />
        </span>
      {{/if}}
    </div>
  {{/if}}
  {{#if @group.pending}}
    <TranscriptDelivery
      @delivery={{@group.pending}}
      @blocked={{@blocked}}
      @checking={{@checking}}
      @edit={{@edit}}
      @retry={{@retry}}
      @check={{@check}}
    />
  {{/if}}
</template>;

const TranscriptDelivery: TOC<{
  Args: {
    delivery: Delivery;
    blocked?: boolean;
    checking?: boolean;
    edit: (delivery: Delivery) => void;
    retry: (delivery: Delivery) => void;
    check: () => unknown;
  };
}> = <template>
  <div class='delivery-state'>
    {{#if @delivery.explanation}}
      <p>{{@delivery.explanation}}</p>
    {{/if}}
    {{#if (eq @delivery.state DeliveryState.NotSent)}}
      <div class='delivery-actions'>
        <button class='text-button' {{on 'click' (fn @edit @delivery)}}>Edit message</button>
        <button class='text-button' disabled={{@blocked}} {{on 'click' (fn @retry @delivery)}}>Retry
          send</button>
      </div>
    {{/if}}
    {{#if (eq @delivery.state DeliveryState.Unconfirmed)}}
      <button class='text-button' disabled={{@checking}} {{on 'click' @check}}>{{if
          @checking
          'Checking…'
          'Check again'
        }}</button>
    {{/if}}
  </div>
</template>;

const TranscriptTools: TOC<{
  Args: { available: boolean; expand: (expanded: boolean) => void };
}> = <template>
  {{#if @available}}
    <div class='transcript-tools' role='group' aria-label='Tool display'>
      <button class='text-button' {{on 'click' (fn @expand true)}}>Expand all tools</button>
      <button class='text-button' {{on 'click' (fn @expand false)}}>Collapse all tools</button>
    </div>
  {{/if}}
</template>;

export default class Transcript extends Component<{
  Args: {
    tasks: TaskView[];
    expertID: string;
    isForeman: boolean;
    focusTask?: string;
    deliveries?: Delivery[];
    edit?: (d: Delivery) => void;
    retry?: (d: Delivery) => void;
    check?: () => unknown;
    blocked?: boolean;
    checking?: boolean;
  };
}> {
  @tracked toolsExpanded = savedExpansion();
  @tracked overrides: Record<string, boolean> = {};
  @tracked unread = false;
  lastFingerprint?: string;
  focused = '';
  setTools = (expanded: boolean) => {
    this.toolsExpanded = expanded;
    this.overrides = {};
    try {
      localStorage.setItem(TOOL_EXPANSION_KEY, String(expanded));
    } catch {
      /* Keep controls usable without storage. */
    }
  };
  changeTool = (key: string, open: boolean) => {
    this.overrides = { ...this.overrides, [key]: open };
  };
  toolOpen = (key: string) => this.overrides[key] ?? this.toolsExpanded;
  get hasTools() {
    return this.args.tasks.some((t) => t.entries.some((e) => e.kind === TranscriptKind.Tool.value));
  }
  get fingerprint() {
    return (
      this.args.tasks
        .map(
          (t) => t.id + ':' + t.status + ':' + t.entries.map((e) => e.id + ':' + e.text).join(','),
        )
        .join('|') + (this.args.deliveries ?? []).map((d) => d.messageID + ':' + d.state).join('|')
    );
  }
  observe = modifier(
    (
      element: HTMLElement,
      [scroller, fingerprint, focus, canScrollToEnd]: [
        MessageScrollerState,
        string,
        string | undefined,
        boolean,
      ],
    ) => {
      const pending = schedule('afterRender', () => {
        if (this.isDestroying) {
          return;
        }
        const changed = this.lastFingerprint !== undefined && fingerprint !== this.lastFingerprint;
        this.lastFingerprint = fingerprint;
        this.focusTurn(element, scroller, focus);
        if (!canScrollToEnd) {
          this.unread = false;
        } else if (changed) {
          this.unread = true;
        }
      });
      return () => cancel(pending);
    },
  );
  private focusTurn(element: HTMLElement, scroller: MessageScrollerState, focus?: string) {
    if (!focus) {
      this.focused = '';
      return;
    }
    if (focus === this.focused) {
      return;
    }
    const target = element.querySelector<HTMLElement>('#task-' + CSS.escape(focus));
    if (target) {
      scroller.userScrollIntent();
      scroller.scrollToMessage(focus, { align: 'center', behavior: 'instant' });
      target.focus({ preventScroll: true });
      this.focused = focus;
    }
  }

  @cached get turns() {
    const agentStyle = agentAppearance(this.args.expertID, this.args.isForeman).style;
    return this.args.tasks
      .map((task) => ({ task, timestamp: readTimestamp(task.created_at) }))
      .sort((a, b) =>
        a.timestamp && b.timestamp
          ? a.timestamp.epochMilliseconds - b.timestamp.epochMilliseconds
          : 0,
      )
      .map(({ task }, index, turns) => {
        const status = taskStatus(task.status);
        const grouped = groupTranscriptEntries(task.entries);
        return {
          ...task,
          status,
          partial: this.args.focusTask === task.id,
          deferLayout: index < turns.length - EAGER_TAIL_TURNS && this.args.focusTask !== task.id,
          groups: grouped.map((entries, index) =>
            this.messageGroup(entries, {
              taskID: task.id,
              status,
              agentStyle,
              last: index === grouped.length - 1,
            }),
          ),
        };
      });
  }
  private messageGroup(
    entries: TranscriptEntry[],
    {
      taskID,
      status,
      agentStyle,
      last,
    }: {
      taskID: string;
      status: ReturnType<typeof taskStatus>;
      agentStyle: ReturnType<typeof agentAppearance>['style'];
      last: boolean;
    },
  ) {
    const first = entries[0]!;
    const speaker = TranscriptRole.valueFor(first.role) ?? TranscriptRole.Unknown;
    const sender = speaker.senderName(this.args.expertID, this.args.isForeman);
    const delivery =
      speaker === TranscriptRole.User
        ? this.args.deliveries?.find((d) => d.messageID === first.id)
        : undefined;
    return {
      id: first.id,
      sender,
      entryStyle: speaker.entryStyle,
      avatar: speaker.icon ? speaker.value : agentStyle,
      avatarIcon: speaker.icon,
      initial: sender.charAt(0),
      agent: speaker === TranscriptRole.Agent,
      date: first.created_at,
      ...transcriptMessageContent(entries, taskID),
      ...messageState(speaker, delivery, { last, status }),
    };
  }

  edit = (delivery: Delivery) => this.args.edit?.(delivery);
  retry = (delivery: Delivery) => this.args.retry?.(delivery);
  check = () => this.args.check?.();
  <template>
    <MessageScrollerProvider
      @explicitContext={{true}}
      @autoScroll={{true}}
      @scrollEdgeThreshold={{LIVE_EDGE_DISTANCE}}
      @defaultScrollPosition={{if @focusTask 'start' 'end'}}
      as |s|
    >
      <s.Root @state={{s.state}} class='transcript-shell'>
        <TranscriptTools @available={{this.hasTools}} @expand={{this.setTools}} />
        <s.Viewport
          @state={{s.state}}
          class='transcript'
          @label='Conversation transcript'
          {{this.observe s.state this.fingerprint @focusTask s.state.scrollable.end}}
        >
          <s.Content @state={{s.state}}>
            {{#each this.turns key='id' as |task|}}
              <s.Item
                @state={{s.state}}
                @as='section'
                @messageId={{task.id}}
                class='message-group
                  {{if task.deferLayout "defer-layout"}}
                  {{if task.partial "selected-turn"}}'
                id='task-{{task.id}}'
                tabindex='-1'
                aria-label='Conversation turn'
              >
                <TranscriptTurnNotice @task={{task}} />
                {{#each task.groups key='id' as |group|}}
                  <TranscriptMessage
                    @group={{group}}
                    @toolOpen={{this.toolOpen}}
                    @changeTool={{this.changeTool}}
                    @blocked={{@blocked}}
                    @checking={{@checking}}
                    @edit={{this.edit}}
                    @retry={{this.retry}}
                    @check={{this.check}}
                  />
                {{else}}
                  <div class='turn-state'>
                    <span class='turn-line'></span>
                    <Status @value={{task.status}} />
                  </div>
                {{/each}}
              </s.Item>
            {{/each}}
          </s.Content>
          <div class='sr-only' role='status'>{{if this.unread 'New messages available'}}</div>
        </s.Viewport>
        {{#if this.unread}}
          <s.Button @state={{s.state}} @direction='end' @behavior='instant' class='new-messages button'>New messages ·
            Jump to latest</s.Button>
        {{/if}}
      </s.Root>
    </MessageScrollerProvider>
  </template>
}
