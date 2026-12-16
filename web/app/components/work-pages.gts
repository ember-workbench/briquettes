import Component from '@glimmer/component';
import { asInput } from '@ember-joinery/ember/components/input';
import { service } from '@ember/service';
import { cached, tracked } from '@glimmer/tracking';
import { destroy } from '@ember/destroyable';
import { on } from '@ember/modifier';
import { fn, hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import {
  GitBranch,
  Plus,
  Search,
  ChevronRight,
  MessageSquare,
  Square,
  Check,
  AlertTriangle,
  Layers,
} from 'lucide';
import Reads, { keys } from '../services/reads';
import { api } from '../api/client';
import { Breadcrumb, Loading, Failure, Status, Markdown, Modal, Button, Icon } from './ui';
import { SandboxState } from './team';
import SwimLanes from './swim-lanes';
import { WorkStatus, workStatus } from '../status';

const WORK_FILTERS = [WorkStatus.Open, WorkStatus.Completed, WorkStatus.Canceled, undefined];

export class WorkPage extends Component {
  @service declare reads: Reads;
  resource?: ReturnType<Reads['work']>;
  get query() {
    return (this.resource ??= this.reads.work(this));
  }
  @tracked filter: WorkStatus | undefined = WorkStatus.Open;
  @tracked search = '';
  get all() {
    return this.query.data?.items ?? [];
  }
  get filters() {
    return WORK_FILTERS.map((status) => ({
      status,
      label: status?.label ?? 'All work',
      count: status ? this.all.filter((i) => i.status === status.value).length : this.all.length,
      selected: this.filter === status,
    }));
  }
  get items() {
    return this.all
      .filter(
        (i) =>
          (!this.filter || i.status === this.filter.value) &&
          (i.title + ' ' + i.repository.name).toLowerCase().includes(this.search.toLowerCase()),
      )
      .map((item) => ({
        ...item,
        state: workStatus(item.status, item.cancellation_requested),
        team: Object.entries(item.experts)
          .filter(([, e]) => e.session_id)
          .map(([role]) => ({ role, initial: role[0]!.toUpperCase() })),
        count: 1 + Object.values(item.experts).filter((e) => e.session_id).length,
      }));
  }
  filterBy = (status: WorkStatus | undefined) => {
    this.filter = status;
  };
  searchFor = (event: Event) => {
    this.search = (event.target as HTMLInputElement).value;
  };
  get emptyTitle() {
    return this.search
      ? 'No matching work'
      : this.filter === WorkStatus.Open
        ? 'A clear factory floor'
        : 'No work items here';
  }
  get emptyText() {
    return this.search
      ? 'Try another title or repository.'
      : !this.all.length
        ? 'Tell the foreman what you need. Work items appear here when it starts coordinating your team.'
        : 'Work matching this status will appear here.';
  }
  <template>
    <div class='page work-page'>
      <div class='page-topline'>
        <span class='eyebrow'>THE FACTORY FLOOR</span>
        <span class='quiet-label'>Work coordinated by your agents</span>
      </div>
      <div class='page-heading'>
        <div>
          <h1>Work in motion<span class='heading-period'>.</span></h1>
          <p>Every work item. Every handoff. One place to follow it.</p>
        </div>
        <LinkTo class='button primary' @route='new-conversation'>
          <Icon @icon={{Plus}} @size={{17}} />
          Start with the foreman
        </LinkTo>
      </div>
      <div class='work-toolbar'>
        <div class='status-filters' role='group' aria-label='Filter work by status'>
          {{#each this.filters as |filter|}}
            <button
              aria-pressed={{filter.selected}}
              {{on 'click' (fn this.filterBy filter.status)}}
            >
              {{filter.label}}
              <span>{{filter.count}}</span>
            </button>
          {{/each}}
        </div>
        <label class='search-field'>
          <Icon @icon={{Search}} @size={{16}} />
          <input
            {{asInput name='work-search'}}
            aria-label='Search work items'
            placeholder='Search work…'
            value={{this.search}}
            {{on 'input' this.searchFor}}
          />
        </label>
      </div>
      {{#if this.query.isPending}}
        <Loading @label='Loading work items' />
      {{else if this.query.isError}}
        <Failure @retry={{this.query.refetch}} />
      {{else if this.items.length}}
        <div class='work-list'>
          {{#each this.items key='id' as |item|}}
            <LinkTo class='work-card' @route='work-item' @model={{item.id}}>
              <div class='work-card-top'>
                <span class='repository-label'>
                  <Icon @icon={{GitBranch}} @size={{14}} />
                  {{item.repository.name}}
                </span>
                <Status @value={{item.state}} />
              </div>
              <h2>{{item.title}}</h2>
              <p>{{item.description}}</p>
              <div class='work-card-bottom'>
                <div class='mini-team' aria-label='{{item.count}} connected agents'>
                  <span class='avatar-foreman'>F</span>
                  {{#each item.team as |member|}}
                    <span class='avatar-{{member.role}}'>{{member.initial}}</span>
                  {{/each}}
                </div>
                <span>
                  Follow the work
                  <Icon @icon={{ChevronRight}} @size={{15}} />
                </span>
              </div>
            </LinkTo>
          {{/each}}
        </div>
      {{else}}
        <div class='empty'>
          <div class='empty-icon' aria-hidden='true'>
            <Icon @icon={{Layers}} @size={{32}} />
          </div>
          <h2>{{this.emptyTitle}}</h2>
          <p>{{this.emptyText}}</p>
          {{#unless this.all.length}}
            <LinkTo class='button primary' @route='new-conversation'>Start a conversation</LinkTo>
          {{/unless}}
        </div>
      {{/if}}
    </div>
  </template>
}
class WorkDetailState {
  @tracked confirm = false;
  @tracked acknowledged = false;
  @tracked pending = false;
  @tracked error = false;

  constructor(readonly query: ReturnType<Reads['item']>) {}
}

export class WorkDetail extends Component<{ Args: { id: string } }> {
  @service declare reads: Reads;
  private current?: WorkDetailState;

  @cached
  get state() {
    if (this.current) destroy(this.current.query);
    return (this.current = new WorkDetailState(this.reads.item(this, this.args.id)));
  }
  get query() {
    return this.state.query;
  }
  get item() {
    return this.query.data;
  }
  get requested() {
    return this.state.acknowledged || !!this.item?.cancellation_requested;
  }
  get isOpen() {
    return this.item?.status === WorkStatus.Open.value;
  }
  open = () => {
    this.state.confirm = true;
  };
  change = (open: boolean) => {
    if (!this.state.pending) this.state.confirm = open;
  };
  keep = () => this.change(false);
  cancel = async () => {
    const { state, item } = this;
    if (state.pending || !item) return;
    state.pending = true;
    state.error = false;
    try {
      await api.cancel(item.id);
      state.acknowledged = true;
      state.confirm = false;
      void this.reads.client.invalidateQueries({ queryKey: keys.item(item.id) });
      void this.reads.client.invalidateQueries({ queryKey: keys.work });
    } catch {
      state.error = true;
    } finally {
      state.pending = false;
    }
  };
  <template>
    {{#if this.query.isPending}}
      <Loading @label='Loading work item' />
    {{else if this.item}}
      <div class='page work-detail'>
        <Breadcrumb
          @section='Work items'
          @route='work-items'
          @title={{this.item.repository.name}}
        />
        <div class='work-detail-heading'>
          <div>
            <div class='work-detail-state'>
              <Status @value={{workStatus this.item.status this.requested}} />
              <span class='repository-label'>
                <Icon @icon={{GitBranch}} @size={{14}} />
                {{this.item.repository.name}}
              </span>
            </div>
            <h1>{{this.item.title}}</h1>
          </div>
          <div class='work-detail-actions'>
            <LinkTo
              class='button secondary'
              @route='conversation'
              @model={{this.item.foreman.session_id}}
              @query={{hash work_item_id=''}}
            >
              <Icon @icon={{MessageSquare}} @size={{16}} />
              Talk to foreman
            </LinkTo>
            {{#if this.isOpen}}
              <Button
                class='button cancel-button'
                disabled={{this.requested}}
                {{on 'click' this.open}}
              >
                <Icon @icon={{Square}} @size={{13}} />
                Cancel work
              </Button>
            {{/if}}
          </div>
        </div>
        {{#if this.requested}}
          {{#if this.isOpen}}
            <div class='inline-warning' role='status'>Cancellation requested. Waiting for Briquettes to
              confirm the item’s state.</div>
          {{/if}}
        {{/if}}
        {{#if this.query.isError}}
          <div class='inline-warning' role='status'>Updates are unavailable. Showing the last loaded
            work item.</div>
        {{/if}}
        <div class='work-brief'>
          <div class='brief-main'>
            <div class='section-label'>THE BRIEF</div>
            <Markdown @text={{this.item.description}} />
          </div>
          <dl class='brief-facts'>
            <div>
              <dt>Repository</dt>
              <dd>{{this.item.repository.name}}</dd>
            </div>
            <div>
              <dt>Base branch</dt>
              <dd>
                <code>{{this.item.repository.base_branch}}</code>
              </dd>
            </div>
            <div>
              <dt>Sandbox</dt>
              <dd>
                <SandboxState @item={{this.item}} />
              </dd>
            </div>
          </dl>
        </div>
        {{#if this.item.completion}}
          <section class='completion-summary'>
            <h2>
              <Icon @icon={{Check}} @size={{18}} />
              Completion summary
            </h2>
            <Markdown @text={{this.item.completion.summary}} />
          </section>
        {{/if}}
        <SwimLanes @item={{this.item}} />
        <Modal
          @open={{this.state.confirm}}
          @change={{this.change}}
          @title='Cancel this work?'
          @description='Briquettes will stop queued work and request cancellation of active agent messages in every connected conversation. History remains available.'
        >
          <div class='cancel-item'>
            <Icon @icon={{AlertTriangle}} @size={{20}} />
            <strong>{{this.item.title}}</strong>
          </div>
          <p class='cancel-note'>Cancellation is best effort if an agent is unavailable. Briquettes’s
            canceled status does not guarantee that an unreachable agent has stopped.</p>
          {{#if this.state.error}}
            <p class='error-text' role='alert'>Could not confirm the cancellation request. Check the
              work item’s state before trying again.</p>
          {{/if}}
          <div class='dialog-actions'>
            <Button
              class='button secondary'
              disabled={{this.state.pending}}
              {{on 'click' this.keep}}
            >
              Keep working
            </Button>
            <Button
              class='button danger'
              disabled={{this.state.pending}}
              {{on 'click' this.cancel}}
            >
              {{if this.state.pending 'Requesting…' 'Cancel this work'}}
            </Button>
          </div>
        </Modal>
      </div>
    {{else}}
      <Failure @message='This work item could not be loaded' @retry={{this.query.refetch}} />
    {{/if}}
  </template>
}
