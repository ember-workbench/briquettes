import Component from '@glimmer/component';
import type { TOC } from '@ember/component/template-only';
import type Owner from '@ember/owner';
import { service } from '@ember/service';
import { LinkTo } from '@ember/routing';
import { ChevronRight, CircleHelp } from 'lucide';
import { eq, Icon, Status } from './ui';
import Reads, { loadedTasks } from '../services/reads';
import type { WorkItem } from '../api/client';
import { workItemTeamMembers, type WorkItemTeamMember } from './work-item-team';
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
const TeamMemberStatus: TOC<{
  Args: { failed?: boolean; task?: { status: string }; pending?: boolean };
}> = <template>
  {{#if @failed}}
    Status unavailable
  {{else if @task}}
    <Status @value={{taskStatus @task.status}} />
  {{else if @pending}}
    Connecting…
  {{else}}
    No activity yet
  {{/if}}
</template>;

type TeamMemberArgs = {
  member: WorkItemTeamMember;
  workItemID: string;
  selected?: string;
};

class TeamMember extends Component<{ Args: TeamMemberArgs }> {
  @service declare reads: Reads;
  readonly query;

  constructor(owner: Owner, args: TeamMemberArgs) {
    super(owner, args);
    const {
      member: { id },
      workItemID,
    } = args;
    this.query = id ? this.reads.conversation(this, id, workItemID) : undefined;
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
      {{#if @member.id}}
        <LinkTo
          @route='work-item.conversation'
          @models={{array @workItemID @member.id}}
          @current-when={{eq @member.id @selected}}
          @activeClass='selected'
          aria-current={{if (eq @member.id @selected) 'page'}}
        >
          <span class='team-avatar avatar-{{@member.style}}' aria-hidden='true'>
            <Icon @icon={{@member.icon}} @size={{17}} />
          </span>
          <span class='team-member-info'>
            <strong>{{@member.label}}</strong>
            <span>
              <TeamMemberStatus
                @failed={{this.query.isError}}
                @task={{this.latest}}
                @pending={{this.query.isPending}}
              />
            </span>
          </span>
          <Icon @icon={{ChevronRight}} @size={{14}} class='team-chevron' />
        </LinkTo>
      {{else}}
        <div class='team-pending'>
          <span class='team-avatar avatar-{{@member.style}}' aria-hidden='true'>
            <Icon @icon={{@member.icon}} @size={{17}} />
          </span>
          <span class='team-member-info'>
            <strong>{{@member.label}}</strong>
            <span>Pending</span>
          </span>
        </div>
      {{/if}}
      {{#if @member.requests.length}}
        <span class='request-count'>
          {{@member.requests.length}}
          {{if (eq @member.requests.length 1) 'request' 'requests'}}
        </span>
      {{/if}}
    </div>
  </template>
}
export default class Team extends Component<{
  Args: { item?: WorkItem; selected?: string };
}> {
  get members() {
    return workItemTeamMembers(this.args.item);
  }
  <template>
    <div class='context-content'>
      {{#let this.members as |members|}}
        <div class='panel-heading'>
          <span>Team</span>
          <span class='panel-count'>{{members.length}}</span>
        </div>
        {{#if @item}}
          <div class='team-list'>
            {{#each members key='identity' as |member|}}
              <TeamMember @member={{member}} @workItemID={{@item.id}} @selected={{@selected}} />
            {{/each}}
          </div>
        {{/if}}
      {{/let}}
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
      {{else}}
        <p class='context-note'>The foreman creates a work item when there’s work to coordinate.
          Connected experts appear here as they join.</p>
      {{/if}}
    </div>
  </template>
}
