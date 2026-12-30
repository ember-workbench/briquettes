import Component from '@glimmer/component';
import type RouterService from '@ember/routing/router-service';
import { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { on } from '@ember/modifier';
import { Form, pojoAdapter, type ErrorMap, type SaveContext } from '@ember-formwright/ember';
import { LinkTo } from '@ember/routing';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { RepositoryAvailability } from '../status';
import type Reads from '../services/reads';
import { Breadcrumb, Loading } from './ui';

const WORK_TITLE_LIMIT = 16 * 1024;
const WORK_DESCRIPTION_LIMIT = 1024 * 1024;
type WorkDraft = { repository: string | null; title: string; description: string };
type RepositoryOption = components['schemas']['RepositoryOption'];
type TeamOption = components['schemas']['Team'];
const repositoryProblem = (repository: RepositoryOption, teams: TeamOption[]) => {
  const availability = RepositoryAvailability.forRepository(repository);
  if (availability !== RepositoryAvailability.Available) return availability.label;
  if (!repository.team_id) return 'Assign an Agent team';
  const team = teams.find((t) => t.id === repository.team_id);
  if (!team || team.archived || team.feedback.some((f) => f.error))
    return 'Agent team needs attention';
  if (!repository.sandbox_template) return 'Assign a sandbox template';
  if (repository.sandbox_template.archived) return 'Select a new sandbox template';
  return '';
};

export default class NewWorkItem extends Component {
  @service declare router: RouterService;
  @service declare reads: Reads;
  private readonly repositoryRead: ReturnType<Reads['repositories']>;
  private readonly teamRead: ReturnType<Reads['teams']>;
  private selectedInitialRepository = false;
  @tracked draft: WorkDraft = { repository: null, title: '', description: '' };
  @tracked error = '';
  readonly titleLimit = WORK_TITLE_LIMIT;
  readonly descriptionLimit = WORK_DESCRIPTION_LIMIT;
  readonly adapter = {
    ...pojoAdapter,
    errorsFor: (_draft: WorkDraft, path: string) => {
      const error = this.error || this.loadError;
      return path === '' && error ? [error] : [];
    },
  };
  get repositories() {
    return this.teamRead?.data && this.repositoryRead?.data?.repositories;
  }
  get loadError() {
    return this.repositoryRead.isError || this.teamRead.isError ? 'Repositories could not be loaded.' : '';
  }
  get repositoryOptions() {
    return (this.repositories ?? []).map((repository) => {
      const problem = repositoryProblem(repository, this.teamRead.data?.teams ?? []);
      const team = repository.team_name ? ` — ${repository.team_name}` : '';
      return {
        id: repository.id,
        label: repository.name + team + (problem ? ` (${problem})` : ''),
        disabled: !!problem,
      };
    });
  }

  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.repositoryRead = this.reads.repositories(this, this.selectInitialRepository);
    this.teamRead = this.reads.teams(this, this.selectInitialRepository);
    this.selectInitialRepository();
  }

  private selectInitialRepository = () => {
    if (!this.repositories || this.selectedInitialRepository) return;
    this.selectedInitialRepository = true;
    const eligible = this.repositoryOptions.filter((repository) => !repository.disabled);
    if (eligible.length === 1) this.draft = { ...this.draft, repository: eligible[0]!.id };
  };

  loadRepositories = () => Promise.all([this.repositoryRead.refetch(), this.teamRead.refetch()]);

  validate = (draft: WorkDraft): ErrorMap<WorkDraft> => {
    const errors: ErrorMap<WorkDraft> = {};
    const encoder = new TextEncoder();
    if (!draft.repository) errors.repository = ['Select a repository.'];
    else if (!this.repositoryOptions.some((r) => r.id === draft.repository && !r.disabled))
      errors.repository = ['Select an eligible repository.'];
    if (!draft.title.trim()) errors.title = ['Enter a title.'];
    else if (encoder.encode(draft.title).length > WORK_TITLE_LIMIT)
      errors.title = ['The title is too long.'];
    if (!draft.description.trim()) errors.description = ['Enter a description.'];
    else if (encoder.encode(draft.description).length > WORK_DESCRIPTION_LIMIT)
      errors.description = ['The description is too long.'];
    return errors;
  };
  clearError = () => {
    this.error = '';
  };
  failed = (error: unknown) => {
    this.error =
      error instanceof Error ? error.message : 'Work item creation could not be confirmed.';
  };
  create = async ({ repository, title, description }: WorkDraft, save: SaveContext) => {
    if (!repository) return;
    this.clearError();
    const item = await api.createWork({
      request_id: save.idempotencyKey,
      repository,
      title,
      description,
    });
    void this.reads.refreshWorkItem(item.id);
    if (!this.isDestroying) await this.router.replaceWith('work-item.index', item.id);
  };

  <template>
    <div class='conversation-workspace'>
      <section class='conversation-main' aria-label='New work item workspace'>
        <header class='workspace-header'>
          <Breadcrumb @section='Work items' @route='work-items' @title='New work item' />
        </header>
        <div class='new-work-item-body'>
          <Form
            class='work-creation-form'
            @name='new-work-item'
            @model={{this.draft}}
            @adapter={{this.adapter}}
            @validator={{this.validate}}
            @onSubmit={{this.create}}
            @failedSubmit={{this.failed}}
            @onChange={{this.clearError}}
            @resetOnDestroy={{false}}
            as |f|
          >
            <h1>New work item</h1>
            <f.Errors class='form-errors' role='alert' />
            {{#if this.repositories}}
              {{#unless this.repositories.length}}<p>No repositories found.
                  <LinkTo @route='repositories'>Open Repositories</LinkTo>.</p>{{/unless}}
              <f.Field
                @for='repository'
                @control='select'
                @label='Repository'
                @options={{this.repositoryOptions}}
                @storeKey={{true}}
                @placeholder='Choose a repository'
                @required={{true}}
              />
              <f.Field
                @for='title'
                @label='Title'
                @required={{true}}
                @maxLength={{this.titleLimit}}
              />
              <f.Field
                @for='description'
                @control='textarea'
                @label='Description'
                @required={{true}}
                @maxLength={{this.descriptionLimit}}
              />
              <button class='button primary' type='submit' disabled={{f.state.isSubmitting}}>
                {{if f.state.isSubmitting 'Creating work item…' 'Create work item'}}
              </button>
            {{else if this.loadError}}
              <button
                class='button secondary'
                type='button'
                {{on 'click' this.loadRepositories}}
              >Retry</button>
            {{else}}
              <Loading @label='Loading repositories' />
            {{/if}}
          </Form>
        </div>
      </section>
    </div>
  </template>
}
