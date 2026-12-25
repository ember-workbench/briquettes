import Component from '@glimmer/component';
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
import { TranscriptKind, TranscriptRole, type TranscriptEntry } from '../transcript-entry';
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
type Turn = Transcript['turns'][number];
type MessageGroup = Turn['groups'][number];

class TranscriptTurnNotice extends Component<{
  Args: {
    task: Pick<Turn, 'content_error' | 'content_truncated' | 'partial' | 'id'>;
  };
}> {
  <template>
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
  </template>
}

class TranscriptByline extends Component<{
  Args: {
    group: MessageGroup;
  };
}> {
  <template>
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
  </template>
}

class TranscriptMessage extends Component<{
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
}> {
  <template>
    <article
      class='speaker-entry entry-{{@group.entryStyle}}'
      aria-label='{{@group.sender}} message'
    >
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
  </template>
}

class TranscriptDelivery extends Component<{
  Args: {
    delivery: Delivery;
    blocked?: boolean;
    checking?: boolean;
    edit: (delivery: Delivery) => void;
    retry: (delivery: Delivery) => void;
    check: () => unknown;
  };
}> {
  <template>
    <div class='delivery-state'>
      {{#if @delivery.explanation}}
        <p>{{@delivery.explanation}}</p>
      {{/if}}
      {{#if (eq @delivery.state DeliveryState.NotSent)}}
        <div class='delivery-actions'>
          <button class='text-button' {{on 'click' (fn @edit @delivery)}}>Edit message</button>
          <button
            class='text-button'
            disabled={{@blocked}}
            {{on 'click' (fn @retry @delivery)}}
          >Retry send</button>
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
  </template>
}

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
        if (this.isDestroying) return;
        const changed = this.lastFingerprint !== undefined && fingerprint !== this.lastFingerprint;
        this.lastFingerprint = fingerprint;
        if (!focus) this.focused = '';
        const target = focus
          ? element.querySelector<HTMLElement>('#task-' + CSS.escape(focus))
          : null;
        if (target && focus && focus !== this.focused) {
          scroller.userScrollIntent();
          scroller.scrollToMessage(focus, { align: 'center', behavior: 'instant' });
          target.focus({ preventScroll: true });
          this.focused = focus;
        }
        if (!canScrollToEnd) this.unread = false;
        else if (changed) this.unread = true;
      });
      return () => cancel(pending);
    },
  );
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
        const grouped: TranscriptEntry[][] = [];
        for (const entry of task.entries) {
          const previous = grouped.at(-1);
          if (entry.role === TranscriptRole.Agent.value && previous?.[0]?.role === entry.role)
            previous.push(entry);
          else grouped.push([entry]);
        }
        return {
          ...task,
          status,
          partial: this.args.focusTask === task.id,
          deferLayout: index < turns.length - EAGER_TAIL_TURNS && this.args.focusTask !== task.id,
          groups: grouped.map((entries, index) => {
            const first = entries[0]!;
            const speaker = TranscriptRole.valueFor(first.role) ?? TranscriptRole.Unknown;
            const agent = speaker === TranscriptRole.Agent;
            const sender = speaker.senderName(this.args.expertID, this.args.isForeman);
            const delivery =
              speaker === TranscriptRole.User
                ? this.args.deliveries?.find((d) => d.messageID === first.id)
                : undefined;
            const pending = delivery?.state !== DeliveryState.Sent ? delivery : undefined;
            const text = entries
              .filter((e) => e.kind !== TranscriptKind.Tool.value)
              .map((e) => e.text)
              .join('\n\n');
            const last = index === grouped.length - 1;
            return {
              id: first.id,
              sender,
              entryStyle: speaker.entryStyle,
              avatar: speaker.icon ? speaker.value : agentStyle,
              avatarIcon: speaker.icon,
              initial: sender.charAt(0),
              agent,
              date: first.created_at,
              text,
              entries: entries.map((e) => ({
                ...e,
                tool: e.kind === TranscriptKind.Tool.value,
                key: JSON.stringify([task.id, e.id]),
              })),
              showState: !agent || last,
              state:
                pending?.state ?? (last && status !== TaskStatus.Unspecified ? status : undefined),
              pending: pending?.state !== DeliveryState.Sending ? pending : undefined,
            };
          }),
        };
      });
  }
  edit = (delivery: Delivery) => this.args.edit?.(delivery);
  retry = (delivery: Delivery) => this.args.retry?.(delivery);
  check = () => this.args.check?.();
  <template>
    <MessageScrollerProvider
      @autoScroll={{true}}
      @scrollEdgeThreshold={{LIVE_EDGE_DISTANCE}}
      @defaultScrollPosition={{if @focusTask 'start' 'end'}}
      as |s|
    >
      <s.Root class='transcript-shell'>
        {{#if this.hasTools}}
          <div class='transcript-tools' role='group' aria-label='Tool display'>
            <button class='text-button' {{on 'click' (fn this.setTools true)}}>Expand all tools</button>
            <button class='text-button' {{on 'click' (fn this.setTools false)}}>Collapse all tools</button>
          </div>
        {{/if}}
        <s.Viewport
          class='transcript'
          @label='Conversation transcript'
          {{this.observe s.state this.fingerprint @focusTask s.state.scrollable.end}}
        >
          <s.Content>
            {{#each this.turns key='id' as |task|}}
              <s.Item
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
          <s.Button @direction='end' @behavior='instant' class='new-messages button'>New messages ·
            Jump to latest</s.Button>
        {{/if}}
      </s.Root>
    </MessageScrollerProvider>
  </template>
}
