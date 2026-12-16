import Component from '@glimmer/component';
import { service } from '@ember/service';
import { destroy } from '@ember/destroyable';
import { on } from '@ember/modifier';
import { array, hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import { MessageSquare } from 'lucide';
import Reads, { loadedTasks } from '../services/reads';
import { Icon, Status, time as formatTime } from './ui';
import type { WorkItem } from '../api/client';
import { AgentRole } from '../agent-role';
import { taskStatus } from '../status';
import { TranscriptKind, TranscriptRole } from '../transcript-entry';
class Lane extends Component<{
  Args: {
    role: AgentRole;
    id?: string;
    scope: string;
    requests: WorkItem['experts'][string]['tasks'];
  };
}> {
  @service declare reads: Reads;
  resource?: ReturnType<Reads['conversation']>;
  resourceKey = '';
  get query() {
    const key = JSON.stringify([this.args.id, this.args.scope]);
    if (!this.resource || key !== this.resourceKey) {
      if (this.resource) destroy(this.resource);
      this.resourceKey = key;
      this.resource = this.reads.conversation(this, this.args.id ?? '', this.args.scope);
    }
    return this.resource;
  }
  get tasks() {
    return loadedTasks(this.query.data?.pages);
  }
  get summary() {
    const count = this.tasks.length;
    return this.args.id
      ? count
        ? count + ' loaded ' + (count === 1 ? 'turn' : 'turns')
        : 'Connected'
      : this.args.requests.length
        ? this.args.requests.length +
          ' recorded ' +
          (this.args.requests.length === 1 ? 'request' : 'requests')
        : 'Not assigned';
  }
  get recorded() {
    return (
      this.args.requests.length && (!this.args.id || (this.query.isSuccess && !this.tasks.length))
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
    <div class='swim-lane lane-{{@role.value}}'>
      <div class='lane-label'>
        <span class='team-avatar avatar-{{@role.value}}'>
          <Icon @icon={{@role.icon}} @size={{19}} />
        </span>
        <div>
          <h3>{{@role.label}}</h3>
          <span>{{this.summary}}</span>
        </div>
      </div>
      <div class='lane-track'>
        {{#if this.recorded}}
          {{#each @requests as |request|}}
            <div class='request-card recorded-request'>
              <span class='status'>Request recorded</span>
              <code>{{request.task_id}}</code>
              <p>{{if @id 'No agent message visible yet' 'No conversation recorded yet'}}</p>
            </div>
          {{/each}}
        {{else if @id}}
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
                @models={{array @id card.id}}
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
                <LinkTo @route='conversation' @model={{@id}} @query={{hash work_item_id=@scope}}>
                  Open conversation
                </LinkTo>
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
    return AgentRole.values.map((role) => {
      if (role === AgentRole.Foreman) {
        return { role, id: this.args.item.foreman.session_id, requests: [] };
      }
      const expert = this.args.item.experts[role.value];
      return { role, id: expert?.session_id || undefined, requests: expert?.tasks ?? [] };
    });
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
        {{#each this.lanes key='role' as |lane|}}
          <Lane
            @role={{lane.role}}
            @id={{lane.id}}
            @scope={{@item.id}}
            @requests={{lane.requests}}
          />
        {{/each}}
      </div>
      <p class='lane-footnote'>Agents can work in parallel and return to earlier requests. Lanes
        show conversations, not a prescribed stage order.</p>
    </section>
  </template>
}
