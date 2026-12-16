import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import type Owner from '@ember/owner';
import { service } from '@ember/service';
import { hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import { ChevronRight, CircleHelp } from 'lucide';
import { Icon, Status } from './ui';
import Reads, { loadedTasks } from '../services/reads';
import type { WorkItem } from '../api/client';
import { AgentRole } from '../agent-role';
import { SandboxStatus, TaskStatus, taskStatus, workStatus } from '../status';

const sandboxStatus = (value: string) => SandboxStatus.valueFor(value) ?? value;
export const SandboxState: TOC<{ Args: { item: WorkItem } }> = <template>
  {{#if @item.sandbox}}
    {{#if @item.sandbox.status}}
      <Status @value={{sandboxStatus @item.sandbox.status}} />
    {{else}}
      <span class='status'>
        <Icon @icon={{CircleHelp}} @size={{13}} />
        Unknown
      </span>
    {{/if}}
  {{else}}
    Not requested
  {{/if}}
  {{#if @item.sandbox.error}}
    <p role='status' class='error-text'>
      Sandbox:
      {{@item.sandbox.error}}
    </p>
  {{/if}}
</template>;
type AgentLinkArgs = {
  role: AgentRole;
  id?: string;
  scope?: string;
  count?: number;
  selected?: string;
};

class AgentLink extends Component<{ Args: AgentLinkArgs }> {
  @service declare reads: Reads;
  readonly query;

  constructor(owner: Owner, args: AgentLinkArgs) {
    super(owner, args);
    const { id, scope } = args;
    this.query = id ? this.reads.conversation(this, id, scope) : undefined;
  }
  get latest() {
    const tasks = loadedTasks(this.query?.data?.pages);
    return (
      tasks.find((task) => {
        const status = TaskStatus.valueFor(task.status);
        return status?.running || status?.waiting;
      }) ?? this.query?.data?.pages[0]?.tasks.at(-1)
    );
  }
  <template>
    <div class='team-member'>
      {{#if @id}}
        <LinkTo
          @route='conversation'
          @model={{@id}}
          @query={{hash work_item_id=(if @scope @scope '')}}
          @current-when={{isSelected @id @selected}}
          @activeClass='selected'
          aria-current={{if (isSelected @id @selected) 'page'}}
        >
          <span class='team-avatar avatar-{{@role.value}}'>
            <Icon @icon={{@role.icon}} @size={{17}} />
          </span>
          <span class='team-member-info'>
            <strong>{{@role.label}}</strong>
            <span>
              {{#if this.query.isError}}
                Status unavailable
              {{else if this.latest}}
                <Status @value={{taskStatus this.latest.status}} />
              {{else if this.query.isPending}}
                Connecting…
              {{else}}
                No requests yet
              {{/if}}
            </span>
          </span>
          <Icon @icon={{ChevronRight}} @size={{14}} class='team-chevron' />
        </LinkTo>
      {{else}}
        <div class='team-unassigned'>
          <span class='team-avatar avatar-{{@role.value}}'>
            <Icon @icon={{@role.icon}} @size={{17}} />
          </span>
          <span class='team-member-info'>
            <strong>{{@role.label}}</strong>
            <span>No conversation yet</span>
          </span>
        </div>
      {{/if}}
      {{#if @count}}
        <span class='request-count'>
          {{@count}}
          {{if (isSelected @count 1) 'request' 'requests'}}
        </span>
      {{/if}}
    </div>
  </template>
}
const isSelected = (a: unknown, b: unknown) => a === b;
export default class Team extends Component<{
  Args: { item?: WorkItem; foremanID?: string; selected?: string };
}> {
  get members() {
    return AgentRole.values.map((role) => {
      const { item, foremanID } = this.args;
      const expert = role === AgentRole.Foreman ? undefined : item?.experts[role.value];
      const id =
        role === AgentRole.Foreman ? (item?.foreman.session_id ?? foremanID) : expert?.session_id;
      return {
        role,
        id,
        count: expert?.tasks.length,
        identity: JSON.stringify([role.value, item?.id, id]),
      };
    });
  }
  get count() {
    return 1 + Object.values(this.args.item?.experts ?? {}).filter((e) => e.session_id).length;
  }
  <template>
    <div class='context-content'>
      <div class='panel-heading'>
        <span>Connected team</span>
        <span class='panel-count'>{{this.count}}</span>
      </div>
      <div class='team-list'>
        {{#each this.members key='identity' as |m|}}
          <AgentLink
            @role={{m.role}}
            @id={{m.id}}
            @scope={{@item.id}}
            @count={{m.count}}
            @selected={{@selected}}
          />
        {{/each}}
      </div>
      {{#if @item}}
        <div class='context-divider'></div>
        <div class='panel-heading'>Work item</div>
        <LinkTo class='context-work-link' @route='work-item' @model={{@item.id}}>
          <Status @value={{workStatus @item.status @item.cancellation_requested}} />
          <strong>{{@item.title}}</strong>
          <span>
            Open work &amp; swim lanes
            <Icon @icon={{ChevronRight}} @size={{14}} />
          </span>
        </LinkTo>
        <div class='context-divider'></div>
        <div class='panel-heading'>Workspace</div>
        <dl class='context-facts'>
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
            <dt>Sandbox</dt>
            <dd>
              <SandboxState @item={{@item}} />
            </dd>
          </div>
        </dl>
      {{else}}
        <p class='context-note'>The foreman creates a work item when there’s work to coordinate.
          Connected experts appear here as they join.</p>
      {{/if}}
    </div>
  </template>
}
