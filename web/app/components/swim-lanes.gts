import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import type Owner from '@ember/owner';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { array } from '@ember/helper';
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
  workItemID: string;
};

const RecordedLaneRequests: TOC<{
  Args: {
    member: WorkItemTeamMember;
  };
}> = <template>
  {{#each @member.requests key='delegation_id' as |request|}}
    <div class='request-card recorded-request'>
      <span class='status'>Request recorded</span>
      <code>{{request.delegation_id}}</code>
      <p>{{if @member.id 'No agent message visible yet' 'No conversation recorded yet'}}</p>
    </div>
  {{/each}}
</template>;

const LaneTurnCard: TOC<{
  Args: {
    card: Lane['cards'][number];
    workItemID: string;
    memberID: WorkItemTeamMember['id'];
  };
}> = <template>
  <LinkTo
    class='request-card'
    @route='work-item.conversation.turn'
    @models={{array @workItemID @memberID @card.id}}
  >
    <div class='request-card-heading'>
      <Status @value={{taskStatus @card.status}} />
      <Icon @icon={{MessageSquare}} @size={{14}} />
    </div>
    <strong>{{@card.prompt}}</strong>
    {{#if @card.response}}
      <p>{{@card.response}}</p>
    {{/if}}
    {{#if @card.created_at}}
      <time class='request-card-time' datetime={{@card.created_at}}>
        {{formatTime @card.created_at}}
      </time>
    {{/if}}
    <span class='request-card-link'>Inspect conversation</span>
  </LinkTo>
</template>;

const LaneActivity: TOC<{
  Args: LaneArgs & {
    cards: Lane['cards'];
    recorded: Lane['recorded'];
    query: Lane['query'];
  };
}> = <template>
  <div class='lane-track'>
    {{#if @recorded}}
      <RecordedLaneRequests @member={{@member}} />
    {{else if @query}}
      {{#if @query.isError}}
        <div class='lane-empty'>
          <span>Status unavailable</span>
          <button type='button' class='text-button' {{on 'click' @query.refetch}}>Retry</button>
        </div>
      {{else if @query.isPending}}
        <div class='lane-empty'>Loading activity…</div>
      {{else}}
        {{#each @cards key='id' as |card|}}
          <LaneTurnCard @card={{card}} @workItemID={{@workItemID}} @memberID={{@member.id}} />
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
    {{#if @query.hasNextPage}}
      <button
        type='button'
        class='button secondary'
        disabled={{@query.isFetchingNextPage}}
        {{on 'click' @query.fetchNextPage}}
      >
        Load more turns
      </button>
    {{/if}}
  </div>
</template>;

class Lane extends Component<{ Args: LaneArgs }> {
  @service declare reads: Reads;
  readonly query;

  constructor(owner: Owner, args: LaneArgs) {
    super(owner, args);
    const {
      member: { id },
      workItemID,
    } = args;
    this.query = id ? this.reads.conversation(this, id, workItemID) : undefined;
  }
  get tasks() {
    return loadedTasks(this.query?.data?.pages);
  }
  get summary() {
    if (!this.args.member.id) {
      return 'Pending';
    }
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
                @route='work-item.conversation'
                @models={{array @workItemID @member.id}}
              >{{@member.label}}</LinkTo>
            {{else}}
              {{@member.label}}
            {{/if}}
          </h3>
          <span role='status'>{{if @member.startup @member.startup this.summary}}</span>
        </div>
      </div>
      <LaneActivity
        @member={{@member}}
        @workItemID={{@workItemID}}
        @cards={{this.cards}}
        @recorded={{this.recorded}}
        @query={{this.query}}
      />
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
          <Lane @member={{member}} @workItemID={{@item.id}} />
        {{/each}}
      </div>
      <p class='lane-footnote'>Agents can work in parallel and return to earlier requests. Lanes
        show conversations, not a prescribed stage order.</p>
    </section>
  </template>
}
