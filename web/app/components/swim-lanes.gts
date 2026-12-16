import Component from '@glimmer/component';
import type Owner from '@ember/owner';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { array, hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import { MessageSquare } from 'lucide';
import Reads, { loadedTasks } from '../services/reads';
import { Icon, Status, time as formatTime } from './ui';
import type { WorkItem } from '../api/client';
import { taskStatus } from '../status';
import { TranscriptKind, TranscriptRole } from '../transcript-entry';
import { workItemTeamMembers, type WorkItemTeamMember } from './work-item-team';
type LaneArgs = {
  member: WorkItemTeamMember;
  scope: string;
};

class Lane extends Component<{ Args: LaneArgs }> {
  @service declare reads: Reads;
  readonly query;

  constructor(owner: Owner, args: LaneArgs) {
    super(owner, args);
    const {
      member: { id },
      scope,
    } = args;
    this.query = id ? this.reads.conversation(this, id, scope) : undefined;
  }
  get tasks() {
    return loadedTasks(this.query?.data?.pages);
  }
  get summary() {
    if (!this.args.member.id) return 'Pending';
    const count = this.tasks.length;
    return count ? count + ' loaded ' + (count === 1 ? 'turn' : 'turns') : 'Connected';
  }
  get recorded() {
    return (
      this.args.member.requests.length &&
      (!this.query || (this.query.isSuccess && !this.tasks.length))
    );
  }
  get cards() {
    return [...this.tasks].reverse().map((task) => ({
      ...task,
      prompt:
        task.entries.find((e) => e.role === TranscriptRole.User.value)?.text.slice(0, 130) ||
        'Agent request',
      response: [...task.entries]
        .reverse()
        .find((e) => e.role === TranscriptRole.Agent.value && e.kind !== TranscriptKind.Tool.value)
        ?.text.slice(0, 160),
    }));
  }
  <template>
    <div class='swim-lane lane-{{@member.style}}'>
      <div class='lane-label'>
        <span class='team-avatar avatar-{{@member.style}}' aria-hidden='true'>
          <Icon @icon={{@member.icon}} @size={{19}} />
        </span>
        <div>
          <h3>
            {{#if @member.id}}
              <LinkTo
                @route='conversation'
                @model={{@member.id}}
                @query={{hash work_item_id=@scope}}
              >{{@member.label}}</LinkTo>
            {{else}}
              {{@member.label}}
            {{/if}}
          </h3>
          <span>{{this.summary}}</span>
        </div>
      </div>
      <div class='lane-track'>
        {{#if this.recorded}}
          {{#each @member.requests key='task_id' as |request|}}
            <div class='request-card recorded-request'>
              <span class='status'>Request recorded</span>
              <code>{{request.task_id}}</code>
              <p>{{if @member.id 'No agent message visible yet' 'No conversation recorded yet'}}</p>
            </div>
          {{/each}}
        {{else if this.query}}
          {{#if this.query.isError}}
            <div class='lane-empty'>
              <span>Status unavailable</span>
              <button class='text-button' {{on 'click' this.query.refetch}}>Retry</button>
            </div>
          {{else if this.query.isPending}}
            <div class='lane-empty'>Loading activity…</div>
          {{else}}
            {{#each this.cards key='id' as |card|}}
              <LinkTo
                class='request-card'
                @route='conversation.turn'
                @models={{array @member.id card.id}}
                @query={{hash work_item_id=@scope}}
              >
                <div class='request-card-heading'>
                  <Status @value={{taskStatus card.status}} />
                  <Icon @icon={{MessageSquare}} @size={{14}} />
                </div>
                <strong>{{card.prompt}}</strong>
                {{#if card.response}}
                  <p>{{card.response}}</p>
                {{/if}}
                {{#if card.created_at}}
                  <time class='request-card-time' datetime={{card.created_at}}>
                    {{formatTime card.created_at}}
                  </time>
                {{/if}}
                <span class='request-card-link'>Inspect conversation</span>
              </LinkTo>
            {{else}}
              <div class='lane-empty'>
                No requests yet
              </div>
            {{/each}}
          {{/if}}
        {{else}}
          <div class='lane-empty'>
            <span class='lane-empty-line'></span>
            No conversation yet
          </div>
        {{/if}}
        {{#if this.query.hasNextPage}}
          <button
            class='button secondary'
            disabled={{this.query.isFetchingNextPage}}
            {{on 'click' this.query.fetchNextPage}}
          >
            Load more turns
          </button>
        {{/if}}
      </div>
    </div>
  </template>
}
export default class SwimLanes extends Component<{ Args: { item: WorkItem } }> {
  get lanes() {
    return workItemTeamMembers(this.args.item);
  }
  <template>
    <section class='swim-lanes' aria-label='Agent swim lanes'>
      <div class='swim-heading'>
        <div>
          <span class='eyebrow'>AGENT ACTIVITY</span>
          <h2>The work, across your team</h2>
        </div>
        <span class='quiet-label'>Parallel lanes · Actual request states</span>
      </div>
      <div class='lanes-board'>
        {{#each this.lanes key='identity' as |member|}}
          <Lane @member={{member}} @scope={{@item.id}} />
        {{/each}}
      </div>
      <p class='lane-footnote'>Agents can work in parallel and return to earlier requests. Lanes
        show conversations, not a prescribed stage order.</p>
    </section>
  </template>
}
