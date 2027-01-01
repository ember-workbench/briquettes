import type { TOC } from '@ember/component/template-only';
import { array } from '@ember/helper';
import { on } from '@ember/modifier';
import { LinkTo } from '@ember/routing';
import { ChevronRight, Users } from 'lucide';
import type { WorkItem } from '../api/client';
import type { components } from '../api/schema';
import { TaskStatus } from '../status';
import Composer from './composer';
import QuestionForm from './question-form';
import Team from './team';
import { Breadcrumb, Failure, Icon, Modal, eq } from './ui';

type HeaderArgs = {
  agentLabel: string;
  title: string;
  subtitle: string;
  live: boolean;
  workItemID?: string;
  openContext: () => void;
};

export const ConversationHeader: TOC<{ Args: HeaderArgs }> = <template>
  <header class='workspace-header'>
    <Breadcrumb @section='Work items' @route='work-items' @title={{@agentLabel}} />
    <div class='workspace-title-row'>
      <h1>{{@title}}</h1>
      <button
        type='button'
        class='icon-button context-toggle'
        aria-label='Show team'
        {{on 'click' @openContext}}
      >
        <Icon @icon={{Users}} @size={{20}} />
      </button>
    </div>
    <div class='workspace-subtitle'>
      <span class='live-indicator {{if @live "live"}}'></span>
      <span>{{@subtitle}}</span>
      {{#if @workItemID}}
        <LinkTo @route='work-item' @model={{@workItemID}}>
          View work
          <Icon @icon={{ChevronRight}} @size={{13}} />
        </LinkTo>
      {{/if}}
    </div>
  </header>
</template>;

type ContextArgs = {
  item?: WorkItem;
  conversationID: string;
  unavailable: boolean;
  retry: () => unknown;
  open: boolean;
  change: (open: boolean) => void;
};

export const ConversationContext: TOC<{ Args: ContextArgs }> = <template>
  <aside class='context-panel' aria-label='Team and work'>
    {{#if @unavailable}}
      <Failure @message='Work context unavailable' @retry={{@retry}} />
    {{else}}
      <Team @item={{@item}} @selected={{@conversationID}} />
    {{/if}}
  </aside>
  <Modal
    @open={{@open}}
    @change={{@change}}
    @title='Team'
    @description='Inspect related conversations and the work they belong to.'
  >
    <Team @item={{@item}} @selected={{@conversationID}} />
  </Modal>
</template>;

type HistoryArgs = {
  activeIncomplete?: boolean;
  updatesUnavailable: boolean;
  hasMore: boolean;
  loadingMore: boolean;
  loadMore: () => unknown;
};

export const ConversationHistoryControls: TOC<{ Args: HistoryArgs }> = <template>
  {{#if @activeIncomplete}}
    <p class='inline-warning'>There are more active requests than this view can load. New messages
      are paused until the active work is resolved.</p>
  {{/if}}
  {{#if @updatesUnavailable}}
    <p role='status' class='inline-warning'>Updates are unavailable. Showing the last loaded
      conversation.</p>
  {{/if}}
  {{#if @hasMore}}
    <button
      type='button'
      class='button text-button history-button'
      disabled={{@loadingMore}}
      {{on 'click' @loadMore}}
    >Load more turns</button>
  {{/if}}
</template>;

type ResponseArgs = {
  isForeman: boolean;
  busy: boolean;
  waiting?: Pick<components['schemas']['TaskView'], 'status' | 'question' | 'input_unsupported'>;
  conversationID: string;
  focusComposer: boolean;
  send: (text: string) => Promise<void>;
  answer: (value: components['schemas']['QuestionAnswer']) => Promise<void>;
  recovery?: { messageID: string; text: string };
  recovered: () => void;
  foremanRoute?: [workItemID: string, conversationID: string];
};

const ForemanStatus: TOC<{ Args: Pick<ResponseArgs, 'busy' | 'waiting'> }> = <template>
  <div class='sr-only' role='status'>{{if
      @waiting
      'The foreman is waiting for your input.'
      (if @busy 'The foreman is working.')
    }}</div>
  {{#if @waiting}}
    <div class='waiting-banner'>{{if
        (eq @waiting.status TaskStatus.AuthRequired.value)
        'The foreman needs authentication. Review its message before continuing.'
        'The foreman is waiting for your input.'
      }}</div>
  {{/if}}
</template>;

const ForemanInput: TOC<{
  Args: Omit<ResponseArgs, 'isForeman' | 'foremanRoute'>;
}> = <template>
  {{#if @waiting.question}}
    {{#each (array @waiting.question) key='id' as |request|}}
      <QuestionForm @request={{request}} @answer={{@answer}} @disabled={{@busy}} />
    {{/each}}
  {{else if @waiting.input_unsupported}}
    <div class='inline-warning'>This message needs an input action that this workspace cannot
      perform. Review its message in your agent’s input/approval surface.</div>
  {{else}}
    <Composer
      @contextId={{@conversationID}}
      @focus={{@focusComposer}}
      @send={{@send}}
      @disabled={{@busy}}
      @recovery={{@recovery}}
      @recovered={{@recovered}}
    />
  {{/if}}
</template>;

const ExpertFooter: TOC<{ Args: Pick<ResponseArgs, 'foremanRoute'> }> = <template>
  <div class='readonly-footer'>
    <span>Read-only expert conversation</span>
    {{#if @foremanRoute}}
      <LinkTo class='button secondary' @route='work-item.conversation' @models={{@foremanRoute}}>
        Return to foreman
        <Icon @icon={{ChevronRight}} @size={{15}} />
      </LinkTo>
    {{/if}}
  </div>
</template>;

export const ConversationResponse: TOC<{ Args: ResponseArgs }> = <template>
  {{#if @isForeman}}
    <ForemanStatus @busy={{@busy}} @waiting={{@waiting}} />
    <ForemanInput
      @busy={{@busy}}
      @waiting={{@waiting}}
      @conversationID={{@conversationID}}
      @focusComposer={{@focusComposer}}
      @send={{@send}}
      @answer={{@answer}}
      @recovery={{@recovery}}
      @recovered={{@recovered}}
    />
  {{else}}
    <ExpertFooter @foremanRoute={{@foremanRoute}} />
  {{/if}}
</template>;
