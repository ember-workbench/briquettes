import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { fn } from '@ember/helper';
import type RouterService from '@ember/routing/router-service';
import Page from '@ember-joinery/ember/components/page';
import { GitBranch } from 'lucide';
import { DirectorySearch, Loading, Failure, FormError, Icon, StatusPill, eq, or } from './ui';
import { api } from '../api/client';
import {
  AgentReadiness,
  RepositoryAssignment,
  RepositoryAvailability,
  RepositoryTemplateFeedback,
} from '../status';
import type Reads from '../services/reads';
import type { components } from '../api/schema';

type Repository = components['schemas']['RepositoryOption'];
type AssignedRepository = RepositoryDirectory['items'][number];
type TeamOption = RepositoryDirectory['activeTeams'][number];
type TemplateOption = RepositoryDirectory['activeTemplates'][number];

class RepositoryTeamAssignment extends Component<{
  Args: {
    repository: Repository;
    teams: TeamOption[];
    saving: boolean;
    change: (event: Event) => Promise<void>;
  };
}> {
  <template>
    <div class='repository-team-cell'>
      <span class='repository-field-label'>Agent team</span>
      <select
        aria-label='Agent team for {{@repository.name}}'
        disabled={{@saving}}
        {{on 'change' @change}}
      >
        <option value='' selected={{eq @repository.team_id undefined}}>Unassigned</option>
        {{#each @teams as |team|}}<option
            value={{team.id}}
            selected={{eq team.id @repository.team_id}}
          >{{team.name}}</option>{{/each}}
      </select>
    </div>
  </template>
}

class RepositoryTemplateAssignment extends Component<{
  Args: {
    repository: AssignedRepository;
    templates: TemplateOption[];
    saving: boolean;
    change: (event: Event) => Promise<void>;
  };
}> {
  <template>
    <div class='repository-template-cell'>
      <span class='repository-field-label'>Sandbox template</span>
      <select
        aria-label='Sandbox template for {{@repository.name}}'
        disabled={{@saving}}
        {{on 'change' @change}}
      >
        <option value='' selected={{eq @repository.sandbox_template undefined}}>Unassigned</option>
        {{#if @repository.sandbox_template.archived}}
          <option
            value={{@repository.sandbox_template.id}}
            selected
            disabled
          >{{@repository.sandbox_template.name}} (archived)</option>
        {{/if}}
        {{#each @templates as |template|}}
          <option
            value={{template.id}}
            selected={{eq template.id @repository.sandbox_template.id}}
          >{{template.name}}</option>
        {{/each}}
      </select>
      {{#if @repository.templateStatus}}
        <small
          class='repository-template-status repository-template-status-{{@repository.templateStatus.value}}'
        >{{@repository.templateStatus.label}}</small>
      {{/if}}
    </div>
  </template>
}

class RepositoryAssignmentRow extends Component<{
  Args: {
    repository: AssignedRepository;
    teams: TeamOption[];
    templates: TemplateOption[];
    saving: boolean;
    assign: (repository: Repository, field: 'team' | 'template', event: Event) => Promise<void>;
  };
}> {
  <template>
    <article class='repository-row'>
      <strong><Icon @icon={{GitBranch}} @size={{16}} />{{@repository.name}}</strong>
      <span><span class='repository-field-label'>Default branch</span>{{@repository.default_branch}}</span>
      <span><span class='repository-field-label'>Availability</span><StatusPill
          @value={{@repository.status}}
        /></span>
      <RepositoryTeamAssignment
        @repository={{@repository}}
        @teams={{@teams}}
        @saving={{@saving}}
        @change={{fn @assign @repository 'team'}}
      />
      <RepositoryTemplateAssignment
        @repository={{@repository}}
        @templates={{@templates}}
        @saving={{@saving}}
        @change={{fn @assign @repository 'template'}}
      />
    </article>
  </template>
}

class RepositoryFilters extends Component<{
  Args: {
    team: string;
    teams: TeamOption[];
    templates: TemplateOption[];
    assignments: RepositoryAssignment[];
    availability: RepositoryAvailability[];
    selectTeam: (event: Event) => void;
    selectTemplate: (event: Event) => void;
    selectAssignment: (event: Event) => void;
    selectAvailability: (event: Event) => void;
  };
}> {
  <template>
    <div class='repository-filters'>
      <select aria-label='Filter by team' {{on 'change' @selectTeam}}>
        <option value='' selected={{eq @team ''}}>All teams</option>
        {{#each @teams as |team|}}<option
            value={{team.id}}
            selected={{eq @team team.id}}
          >{{team.name}}</option>{{/each}}
      </select>
      <select aria-label='Filter by sandbox template' {{on 'change' @selectTemplate}}>
        <option value=''>All templates</option>
        <option value='unassigned'>Unassigned</option>
        {{#each @templates as |template|}}
          <option value={{template.id}}>{{template.name}}{{if
              template.archived
              ' (archived)'
            }}</option>
        {{/each}}
      </select>
      <select aria-label='Filter by assignment' {{on 'change' @selectAssignment}}>
        <option value=''>All assignments</option>
        {{#each @assignments as |assignment|}}
          <option value={{assignment.value}}>{{assignment.label}}</option>
        {{/each}}
      </select>
      <select aria-label='Filter by availability' {{on 'change' @selectAvailability}}>
        <option value=''>All availability</option>
        {{#each @availability as |availability|}}
          <option value={{availability.value}}>{{availability.label}}</option>
        {{/each}}
      </select>
    </div>
  </template>
}

export class RepositoryDirectory extends Component<{ Args: { team: string } }> {
  @service declare reads: Reads;
  @service declare router: RouterService;
  readonly query;
  readonly teams;
  readonly templates;
  @tracked templateFilter = '';
  @tracked search = '';
  @tracked availability?: RepositoryAvailability;
  @tracked assignment?: RepositoryAssignment;
  readonly availabilityOptions = [
    RepositoryAvailability.Available,
    RepositoryAvailability.Archived,
    RepositoryAvailability.Unavailable,
  ];
  readonly assignmentOptions: RepositoryAssignment[] = RepositoryAssignment.values;
  @tracked saving = false;
  @tracked error = '';
  constructor(...args: ConstructorParameters<typeof Component<{ Args: { team: string } }>>) {
    super(...args);
    this.query = this.reads.repositories(this);
    this.teams = this.reads.teams(this);
    this.templates = this.reads.sandboxTemplates(this);
  }
  get allTeams() {
    return this.teams.data?.teams ?? [];
  }
  get activeTeams() {
    return (this.teams.data?.teams ?? []).filter((t) => !t.archived);
  }
  get allTemplates() {
    return this.templates.data?.sandbox_templates ?? [];
  }
  get activeTemplates() {
    return this.allTemplates.filter((t) => !t.archived);
  }
  selectTemplate = (event: Event) => {
    this.templateFilter = (event.target as HTMLSelectElement).value;
  };
  searchFor = (value: string) => {
    this.search = value;
  };
  selectAvailability = (event: Event) => {
    this.availability = RepositoryAvailability.valueFor((event.target as HTMLSelectElement).value);
  };
  selectAssignment = (event: Event) => {
    this.assignment = RepositoryAssignment.valueFor((event.target as HTMLSelectElement).value);
  };
  selectTeam = (event: Event) => {
    void this.router.transitionTo('repositories', {
      queryParams: { team: (event.target as HTMLSelectElement).value },
    });
  };
  get items() {
    return (this.query.data?.repositories ?? [])
      .map((r) => ({
        ...r,
        status: RepositoryAvailability.forRepository(r),
        assignment: RepositoryAssignment.forRepository(r),
        templateStatus: r.sandbox_template?.archived
          ? RepositoryTemplateFeedback.Archived
          : r.sandbox_template
            ? AgentReadiness.valueFor(r.sandbox_template.readiness)
            : r.archived
              ? undefined
              : RepositoryTemplateFeedback.Unassigned,
      }))
      .filter(
        (r) =>
          r.name.toLowerCase().includes(this.search.trim().toLowerCase()) &&
          (!this.availability || this.availability === r.status) &&
          (!this.assignment || this.assignment === r.assignment) &&
          (!this.args.team || r.team_id === this.args.team) &&
          (!this.templateFilter ||
            (this.templateFilter === 'unassigned'
              ? !r.sandbox_template
              : r.sandbox_template?.id === this.templateFilter)),
      );
  }
  assign = async (repository: Repository, field: 'team' | 'template', event: Event) => {
    if (this.saving) {
      return;
    }
    const select = event.target as HTMLSelectElement;
    const assignment = {
      team: repository.team_id ?? null,
      template: repository.sandbox_template?.id ?? null,
    };
    const previousValue = assignment[field];
    assignment[field] = select.value || null;
    this.saving = true;
    this.error = '';
    try {
      await api.assignRepository(
        repository.id,
        repository.assignment_version,
        assignment.team,
        assignment.template,
      );
      await this.reads.refreshConfiguration();
    } catch (error) {
      this.error = error instanceof Error ? error.message : 'The assignment could not be saved.';
      select.value = previousValue ?? '';
      await this.query.refetch();
    } finally {
      this.saving = false;
    }
  };
  <template>
    <Page class='page directory-page agent-page' @name='repositories' as |page|>
      <page.Header>
        <page.Title>Repositories<span class='heading-period'>.</span></page.Title>
        <page.Description>Assign an Agent team and a sandbox template to each repository that needs
          new work.</page.Description>
        <page.HeaderFooter class='directory-toolbar'>
          <RepositoryFilters
            @team={{@team}}
            @teams={{this.allTeams}}
            @templates={{this.allTemplates}}
            @assignments={{this.assignmentOptions}}
            @availability={{this.availabilityOptions}}
            @selectTeam={{this.selectTeam}}
            @selectTemplate={{this.selectTemplate}}
            @selectAssignment={{this.selectAssignment}}
            @selectAvailability={{this.selectAvailability}}
          />
          <DirectorySearch
            @name='repository-search'
            @label='Search repositories'
            @placeholder='Search repositories…'
            @value={{this.search}}
            @onValueChange={{this.searchFor}}
          />
        </page.HeaderFooter>
      </page.Header>
      <page.Body>
        {{#if this.error}}<FormError @message={{this.error}} />{{/if}}
        {{#if (or this.query.isPending this.templates.isPending this.teams.isPending)}}<Loading
            @label='Loading repositories'
          />
        {{else if this.query.isError}}<Failure @retry={{this.query.refetch}} />
        {{else if this.templates.isError}}<Failure @retry={{this.templates.refetch}} />
        {{else if this.teams.isError}}<Failure @retry={{this.teams.refetch}} />
        {{else}}
          <div class='repository-list'>
            <div class='repository-row repository-table-heading'><span>Repository</span><span
              >Default branch</span><span>Availability</span><span>Agent team</span><span>Sandbox
                template</span></div>
            {{#each this.items key='id' as |repository|}}
              <RepositoryAssignmentRow
                @repository={{repository}}
                @teams={{this.activeTeams}}
                @templates={{this.activeTemplates}}
                @saving={{this.saving}}
                @assign={{this.assign}}
              />
            {{else}}<div class='empty'><h2>No repositories found</h2></div>{{/each}}
          </div>
        {{/if}}
      </page.Body>
    </Page>
  </template>
}
