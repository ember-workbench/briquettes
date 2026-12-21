import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { fn } from '@ember/helper';
import type RouterService from '@ember/routing/router-service';
import Page from '@ember-joinery/ember/components/page';
import { GitBranch } from 'lucide';
import { DirectorySearch, Loading, Failure, FormError, Icon, StatusPill, eq } from './ui';
import { api } from '../api/client';
import { RepositoryAssignment, RepositoryAvailability } from '../status';
import type Reads from '../services/reads';
import type { components } from '../api/schema';

type Repository = components['schemas']['RepositoryOption'];
export class RepositoryDirectory extends Component<{ Args: { team: string } }> {
  @service declare reads: Reads;
  @service declare router: RouterService;
  readonly query;
  readonly teams;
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
  }
  get allTeams() {
    return this.teams.data?.teams ?? [];
  }
  get activeTeams() {
    return (this.teams.data?.teams ?? []).filter((t) => !t.archived);
  }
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
      }))
      .filter(
        (r) =>
          r.name.toLowerCase().includes(this.search.trim().toLowerCase()) &&
          (!this.availability || this.availability === r.status) &&
          (!this.assignment || this.assignment === r.assignment) &&
          (!this.args.team || r.team_id === this.args.team),
      );
  }
  assign = async (repository: Repository, event: Event) => {
    if (this.saving) return;
    const select = event.target as HTMLSelectElement;
    this.saving = true;
    this.error = '';
    try {
      await api.assignRepository(
        repository.id,
        repository.assignment_version,
        select.value || null,
      );
      await this.reads.refreshConfiguration();
    } catch (error) {
      this.error = error instanceof Error ? error.message : 'The assignment could not be saved.';
      select.value = repository.team_id ?? '';
      await this.query.refetch();
    } finally {
      this.saving = false;
    }
  };
  <template>
    <Page class='page directory-page agent-page' @name='repositories' as |page|>
      <page.Header>
        <page.Title>Repositories<span class='heading-period'>.</span></page.Title>
        <page.Description>Assign an Agent team to each repository that can receive new work.</page.Description>
        <page.HeaderFooter class='directory-toolbar'>
          <div class='repository-filters'>
            <select aria-label='Filter by team' {{on 'change' this.selectTeam}}>
              <option value='' selected={{eq @team ''}}>All teams</option>
              {{#each this.allTeams as |team|}}<option
                  value={{team.id}}
                  selected={{eq @team team.id}}
                >{{team.name}}</option>{{/each}}
            </select>
            <select aria-label='Filter by assignment' {{on 'change' this.selectAssignment}}>
              <option value=''>All assignments</option>
              {{#each this.assignmentOptions as |assignment|}}
                <option value={{assignment.value}}>{{assignment.label}}</option>
              {{/each}}
            </select>
            <select aria-label='Filter by availability' {{on 'change' this.selectAvailability}}>
              <option value=''>All availability</option>
              {{#each this.availabilityOptions as |availability|}}
                <option value={{availability.value}}>{{availability.label}}</option>
              {{/each}}
            </select>
          </div>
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
        {{#if this.query.isPending}}<Loading @label='Loading repositories' />
        {{else if this.query.isError}}<Failure @retry={{this.query.refetch}} />
        {{else}}
          <div class='repository-list'>
            <div class='repository-row repository-table-heading'><span>Repository</span><span
              >Default branch</span><span>Availability</span><span>Agent team</span></div>
            {{#each this.items key='id' as |repository|}}
              <article class='repository-row'>
                <strong><Icon @icon={{GitBranch}} @size={{16}} />{{repository.name}}</strong>
                <span>{{repository.default_branch}}</span>
                <span><StatusPill @value={{repository.status}} /></span>
                <select
                  aria-label='Agent team for {{repository.name}}'
                  disabled={{this.saving}}
                  {{on 'change' (fn this.assign repository)}}
                >
                  <option
                    value=''
                    selected={{eq repository.team_id undefined}}
                  >{{RepositoryAssignment.Unassigned.label}}</option>
                  {{#each this.activeTeams as |team|}}<option
                      value={{team.id}}
                      selected={{eq team.id repository.team_id}}
                    >{{team.name}}</option>{{/each}}
                </select>
              </article>
            {{else}}<div class='empty'><h2>No repositories found</h2></div>{{/each}}
          </div>
        {{/if}}
      </page.Body>
    </Page>
  </template>
}
