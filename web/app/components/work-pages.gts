import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import type Owner from '@ember/owner';
import Page from '@ember-joinery/ember/components/page';
import Card from '@ember-joinery/ember/components/card';
import Avatar from '@ember-joinery/ember/components/avatar';
import ToggleGroup from '@ember-joinery/ember/components/toggle-group';
import { asButton } from '@ember-joinery/ember/components/button';
import { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { array } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import { GitBranch, MessageSquare, Square, Check, Layers } from 'lucide';
import type Reads from '../services/reads';
import { api, ApiError } from '../api/client';
import {
  Loading,
  Failure,
  StatusPill,
  Markdown,
  Icon,
  eq,
  DirectorySearch,
  DirectoryCardAction,
  PageBackLink,
} from './ui';
import { SandboxState } from './team';
import SwimLanes from './swim-lanes';
import WorkItemStatusControl from './work-item-status-control';
import { canCancelWork, WorkStatus, workStatus } from '../status';
import { foremanContext, workItemTeamMembers } from './work-item-team';

const WORK_FILTERS = [WorkStatus.Open, WorkStatus.Completed, WorkStatus.Canceled, undefined];
const ALL_WORK_FILTER = 'all';

const WorkDirectoryCard: TOC<{
  Args: {
    item: WorkPage['items'][number];
  };
}> = <template>
  <Card class='directory-card work-card' @name={{@item.id}} as |c|>
    <c.Header>
      <div class='directory-card-top'>
        <span class='repository-label'>
          <Icon @icon={{GitBranch}} @size={{14}} />
          {{@item.repository.name}}
        </span>
        <StatusPill @value={{@item.state}} />
      </div>
      <h2 {{c.title}}><LinkTo @route='work-item' @model={{@item.id}}>{{@item.title}}</LinkTo></h2>
      <c.Description>{{@item.description}}</c.Description>
    </c.Header>
    <c.Footer>
      <div
        class='mini-team'
        role='group'
        aria-label='{{@item.team.length}} {{if (eq @item.team.length 1) "agent" "agents"}}'
      >
        {{#each @item.team key='identity' as |member|}}
          <Avatar
            @size='sm'
            class='avatar-{{member.style}}'
            title='{{member.label}}{{unless member.id " (Pending)"}}'
            as |a|
          ><a.Fallback>{{member.initial}}</a.Fallback></Avatar>
        {{/each}}
        {{#if @item.pendingCount}}
          <small class='mini-team-pending'>{{@item.pendingCount}} pending</small>
        {{/if}}
      </div>
      <DirectoryCardAction @label='Follow the work' />
    </c.Footer>
  </Card>
</template>;

const WorkItemBrief: TOC<{
  Args: {
    item: NonNullable<WorkDetail['item']>;
  };
}> = <template>
  <div class='work-brief'>
    <div class='brief-main'>
      <div class='section-label'>THE BRIEF</div>
      <Markdown @text={{@item.description}} />
    </div>
    <dl class='brief-facts'>
      <div>
        <dt>Repository</dt>
        <dd>{{@item.repository.name}}</dd>
      </div>
      <div>
        <dt>Base branch</dt>
        <dd>
          <code>{{@item.repository.base_branch}}</code>
        </dd>
      </div>
      <div>
        <dt>Sandbox template</dt>
        <dd>{{@item.sandbox_template.name}}</dd>
      </div>
      <div>
        <dt>Sandbox</dt>
        <dd>
          <SandboxState @item={{@item}} />
        </dd>
      </div>
    </dl>
  </div>
</template>;

const WorkCompletionSummary: TOC<{
  Args: {
    summary: string;
    status: string;
    canceled: boolean;
  };
}> = <template>
  <section class='completion-summary' data-outcome={{@status}}>
    <h2>
      <Icon @icon={{if @canceled Square Check}} @size={{18}} />
      {{if @canceled 'Cancellation message' 'Completion summary'}}
    </h2>
    <Markdown @text={{@summary}} />
  </section>
</template>;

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
    if (value) {
      this.filter = WORK_FILTERS.find((status) => status?.value === value);
    }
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
              <WorkDirectoryCard @item={{item}} />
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
function closureFailure(error: unknown) {
  if (error instanceof ApiError && error.status < 500) {
    return 'Briquettes did not accept the request. Check the saved status before you try again.';
  }
  return 'Could not confirm the request. Check the saved status before you try again.';
}

const WorkItemNotices: TOC<{
  Args: { closure: string; waiting: boolean; stale: boolean };
}> = <template>
  {{#if @closure}}
    <div class='inline-warning' role='status'>{{@closure}}</div>
  {{else if @waiting}}
    <div class='inline-warning' role='status'>Briquettes accepted the request. Waiting for the saved
      status.</div>
  {{/if}}
  {{#if @stale}}
    <div class='inline-warning' role='status'>Updates are unavailable. Showing the last loaded work
      item.</div>
  {{/if}}
</template>;

export class WorkDetail extends Component<{ Args: { id: string } }> {
  @service declare reads: Reads;
  readonly query;

  @tracked closureNotice = '';
  @tracked acknowledged = false;

  constructor(owner: Owner, args: { id: string }) {
    super(owner, args);
    this.query = this.reads.item(this, args.id);
  }

  get item() {
    return this.query.data;
  }
  get status() {
    return this.item && WorkStatus.valueFor(this.item.status);
  }
  get canceled() {
    return this.status === WorkStatus.Canceled;
  }
  get foremanContext() {
    return foremanContext(this.item);
  }
  get waitingForOutcome() {
    return this.acknowledged && canCancelWork(this.status);
  }
  private canSubmitClosure(outcome: WorkStatus) {
    return (
      canCancelWork(this.status) &&
      (outcome !== WorkStatus.Completed || this.status === WorkStatus.Open)
    );
  }
  submitClosure = async (outcome: WorkStatus, summary: string) => {
    const item = this.item;
    if (!item || !this.canSubmitClosure(outcome)) {
      return;
    }
    this.closureNotice = '';
    this.acknowledged = false;
    const closeItem = outcome === WorkStatus.Completed ? api.complete : api.cancel;
    try {
      await closeItem(item.id, summary);
      if (!this.isDestroying) {
        this.acknowledged = true;
      }
    } catch (error) {
      if (!this.isDestroying) {
        this.closureNotice = closureFailure(error);
      }
    } finally {
      await this.reads.refreshWorkItem(item.id);
    }
  };
  <template>
    {{#if this.query.isPending}}
      <Loading @label='Loading work item' />
    {{else if this.item}}
      <Page class='page directory-page work-detail' @name='work-item' as |page|>
        <page.Header>
          <page.Nav>
            <PageBackLink @route='work-items' @label='All work items' />
          </page.Nav>
          <div class='work-detail-heading'>
            <page.Title>{{this.item.title}}</page.Title>
            <div class='work-detail-actions'>
              {{#if this.foremanContext}}
                <LinkTo
                  class='button secondary'
                  @route='work-item.conversation'
                  @models={{array this.item.id this.foremanContext}}
                >
                  <Icon @icon={{MessageSquare}} @size={{16}} />
                  Talk to foreman
                </LinkTo>
              {{/if}}
              {{#if this.status}}
                <WorkItemStatusControl
                  @title={{this.item.title}}
                  @status={{this.status}}
                  @submit={{this.submitClosure}}
                />
              {{/if}}
            </div>
          </div>
        </page.Header>
        <WorkItemNotices
          @closure={{this.closureNotice}}
          @waiting={{this.waitingForOutcome}}
          @stale={{this.query.isError}}
        />
        <WorkItemBrief @item={{this.item}} />
        {{#if this.item.summary}}
          <WorkCompletionSummary
            @summary={{this.item.summary}}
            @status={{this.item.status}}
            @canceled={{this.canceled}}
          />
        {{/if}}
        <SwimLanes @item={{this.item}} />
      </Page>
    {{else}}
      <Failure @message='This work item could not be loaded' @retry={{this.query.refetch}} />
    {{/if}}
  </template>
}
