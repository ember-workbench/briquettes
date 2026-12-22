import Component from '@glimmer/component';
import type Owner from '@ember/owner';
import Page from '@ember-joinery/ember/components/page';
import Card from '@ember-joinery/ember/components/card';
import Avatar from '@ember-joinery/ember/components/avatar';
import ToggleGroup from '@ember-joinery/ember/components/toggle-group';
import { asButton } from '@ember-joinery/ember/components/button';
import { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { array } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import { GitBranch, MessageSquare, Square, Check, AlertTriangle, Layers } from 'lucide';
import type Reads from '../services/reads';
import { api } from '../api/client';
import {
  Breadcrumb,
  Loading,
  Failure,
  Status,
  StatusPill,
  Markdown,
  Modal,
  Button,
  Icon,
  eq,
  DirectorySearch,
  DirectoryCardAction,
} from './ui';
import { SandboxState } from './team';
import SwimLanes from './swim-lanes';
import { WorkStatus, workStatus } from '../status';
import { workItemTeamMembers } from './work-item-team';

const WORK_FILTERS = [WorkStatus.Open, WorkStatus.Completed, WorkStatus.Canceled, undefined];
const ALL_WORK_FILTER = 'all';

export class WorkPage extends Component {
  @service declare reads: Reads;
  readonly query;
  @tracked filter: WorkStatus | undefined = WorkStatus.Open;
  @tracked search = '';

  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.query = this.reads.work(this);
  }
  get all() {
    return this.query.data?.items ?? [];
  }
  get filters() {
    return WORK_FILTERS.map((status) => ({
      value: status?.value ?? ALL_WORK_FILTER,
      label: status?.label ?? 'All work',
      count: status ? this.all.filter((i) => i.status === status.value).length : this.all.length,
    }));
  }
  get filterValue() {
    return this.filter?.value ?? ALL_WORK_FILTER;
  }
  get items() {
    return this.all
      .filter(
        (i) =>
          (!this.filter || i.status === this.filter.value) &&
          (i.title + ' ' + i.repository.name).toLowerCase().includes(this.search.toLowerCase()),
      )
      .map((item) => {
        const team = workItemTeamMembers(item);
        return {
          ...item,
          state: workStatus(item.status, item.cancellation_requested),
          team,
          pendingCount: team.filter((member) => !member.id).length,
        };
      });
  }
  filterBy = (value: string) => {
    if (value) this.filter = WORK_FILTERS.find((status) => status?.value === value);
  };
  searchFor = (value: string) => {
    this.search = value;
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
        ? 'Create a work item to start coordinating its team.'
        : 'Work matching this status will appear here.';
  }
  <template>
    <Page class='page directory-page work-page' @name='work-items' as |page|>
      <page.Header>
        <page.Title>Work in motion<span class='heading-period'>.</span></page.Title>
        <page.Description>Every work item. Every handoff. One place to follow it.</page.Description>
        <page.HeaderFooter class='directory-toolbar'>
          <ToggleGroup
            @type='single'
            @name='work-filter'
            @value={{this.filterValue}}
            @onValueChange={{this.filterBy}}
            class='directory-filters'
            aria-label='Filter work by status'
            as |g|
          >
            {{#each this.filters as |filter|}}
              <g.Item @value={{filter.value}}>
                {{filter.label}}
                <span>{{filter.count}}</span>
              </g.Item>
            {{/each}}
          </ToggleGroup>
          <DirectorySearch
            @name='work-search'
            @label='Search work items'
            @placeholder='Search work…'
            @value={{this.search}}
            @onValueChange={{this.searchFor}}
          />
        </page.HeaderFooter>
      </page.Header>
      <page.Body>
        {{#if this.query.isPending}}
          <Loading @label='Loading work items' />
        {{else if this.query.isError}}
          <Failure @retry={{this.query.refetch}} />
        {{else if this.items.length}}
          <div class='directory-grid'>
            {{#each this.items key='id' as |item|}}
              <Card class='directory-card work-card' @name={{item.id}} as |c|>
                <c.Header>
                  <div class='directory-card-top'>
                    <span class='repository-label'>
                      <Icon @icon={{GitBranch}} @size={{14}} />
                      {{item.repository.name}}
                    </span>
                    <StatusPill @value={{item.state}} />
                  </div>
                  <h2 {{c.title}}><LinkTo
                      @route='work-item'
                      @model={{item.id}}
                    >{{item.title}}</LinkTo></h2>
                  <c.Description>{{item.description}}</c.Description>
                </c.Header>
                <c.Footer>
                  <div
                    class='mini-team'
                    role='group'
                    aria-label='{{item.team.length}} {{if
                      (eq item.team.length 1)
                      "agent"
                      "agents"
                    }}'
                  >
                    {{#each item.team key='identity' as |member|}}
                      <Avatar
                        @size='sm'
                        class='avatar-{{member.style}}'
                        title='{{member.label}}{{unless member.id " (Pending)"}}'
                        as |a|
                      ><a.Fallback>{{member.initial}}</a.Fallback></Avatar>
                    {{/each}}
                    {{#if item.pendingCount}}
                      <small class='mini-team-pending'>{{item.pendingCount}} pending</small>
                    {{/if}}
                  </div>
                  <DirectoryCardAction @label='Follow the work' />
                </c.Footer>
              </Card>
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
              <LinkTo class='button primary' @route='new-work-item' {{asButton}}>New work item</LinkTo>
            {{/unless}}
          </div>
        {{/if}}
      </page.Body>
    </Page>
  </template>
}
export class WorkDetail extends Component<{ Args: { id: string } }> {
  @service declare reads: Reads;
  readonly query;

  @tracked confirm = false;
  @tracked acknowledged = false;
  @tracked pending = false;
  @tracked error = false;

  constructor(owner: Owner, args: { id: string }) {
    super(owner, args);
    this.query = this.reads.item(this, args.id);
  }

  get item() {
    return this.query.data;
  }
  get requested() {
    return this.acknowledged || !!this.item?.cancellation_requested;
  }
  get isOpen() {
    return this.item?.status === WorkStatus.Open.value;
  }
  open = () => {
    this.confirm = true;
  };
  change = (open: boolean) => {
    if (!this.pending) this.confirm = open;
  };
  keep = () => this.change(false);
  cancel = async () => {
    const item = this.item;
    if (this.pending || !item) return;
    this.pending = true;
    this.error = false;
    try {
      await api.cancel(item.id);
      void this.reads.refreshWorkItem(item.id);
      if (!this.isDestroying) {
        this.acknowledged = true;
        this.confirm = false;
      }
    } catch {
      if (!this.isDestroying) this.error = true;
    } finally {
      if (!this.isDestroying) this.pending = false;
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
              @route='work-item.conversation'
              @models={{array this.item.id this.item.foreman.session_id}}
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
              <dt>Sandbox template</dt>
              <dd>{{this.item.sandbox_template.name}}</dd>
            </div>
            <div>
              <dt>Sandbox</dt>
              <dd>
                <SandboxState @item={{this.item}} />
              </dd>
            </div>
          </dl>
        </div>
        {{#if this.item.summary}}
          <section class='completion-summary'>
            <h2>
              <Icon @icon={{Check}} @size={{18}} />
              Completion summary
            </h2>
            <Markdown @text={{this.item.summary}} />
          </section>
        {{/if}}
        <SwimLanes @item={{this.item}} />
        <Modal
          @open={{this.confirm}}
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
          {{#if this.error}}
            <p class='error-text' role='alert'>Could not confirm the cancellation request. Check the
              work item’s state before trying again.</p>
          {{/if}}
          <div class='dialog-actions'>
            <Button class='button secondary' disabled={{this.pending}} {{on 'click' this.keep}}>
              Keep working
            </Button>
            <Button class='button danger' disabled={{this.pending}} {{on 'click' this.cancel}}>
              {{if this.pending 'Requesting…' 'Cancel this work'}}
            </Button>
          </div>
        </Modal>
      </div>
    {{else}}
      <Failure @message='This work item could not be loaded' @retry={{this.query.refetch}} />
    {{/if}}
  </template>
}
