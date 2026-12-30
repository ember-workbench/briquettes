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
  if (availability !== RepositoryAvailability.Available) {
    return availability.label;
  }
  if (!repository.team_id) {
    return 'Assign an Agent team';
  }
  const team = teams.find((t) => t.id === repository.team_id);
  if (!team || team.archived || team.feedback.some((f) => f.error)) {
    return 'Agent team needs attention';
  }
  if (!repository.sandbox_template) {
    return 'Assign a sandbox template';
  }
  if (repository.sandbox_template.archived) {
    return 'Select a new sandbox template';
  }
  return '';
};

type RepositoryChoice = { id: string; label: string; disabled: boolean };

function initialDraft(options: RepositoryChoice[]): WorkDraft {
  const eligible = options.filter((option) => !option.disabled);
  return {
    repository: eligible.length === 1 ? eligible[0].id : null,
    title: '',
    description: '',
  };
}

class WorkItemForm extends Component<{ Args: { options: RepositoryChoice[] } }> {
  @service declare router: RouterService;
  @service declare reads: Reads;
  readonly draft = initialDraft(this.args.options);
  @tracked error = '';
  readonly titleLimit = WORK_TITLE_LIMIT;
  readonly descriptionLimit = WORK_DESCRIPTION_LIMIT;
  readonly adapter = {
    ...pojoAdapter,
    errorsFor: (_draft: WorkDraft, path: string) => (path === '' && this.error ? [this.error] : []),
  };
  validate = (draft: WorkDraft): ErrorMap<WorkDraft> => {
    const errors: ErrorMap<WorkDraft> = {};
    const encoder = new TextEncoder();
    if (!draft.repository) {
      errors.repository = ['Select a repository.'];
    } else if (!this.args.options.some((r) => r.id === draft.repository && !r.disabled)) {
      errors.repository = ['Select an eligible repository.'];
    }
    if (!draft.title.trim()) {
      errors.title = ['Enter a title.'];
    } else if (encoder.encode(draft.title).length > WORK_TITLE_LIMIT) {
      errors.title = ['The title is too long.'];
    }
    if (!draft.description.trim()) {
      errors.description = ['Enter a description.'];
    } else if (encoder.encode(draft.description).length > WORK_DESCRIPTION_LIMIT) {
      errors.description = ['The description is too long.'];
    }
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
    if (!repository) {
      return;
    }
    this.clearError();
    const item = await api.createWork({
      request_id: save.idempotencyKey,
      repository,
      title,
      description,
    });
    void this.reads.refreshWorkItem(item.id);
    if (!this.isDestroying) {
      await this.router.replaceWith('work-item.index', item.id);
    }
  };

  <template>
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
      {{#unless @options.length}}<p>No repositories found.
          <LinkTo @route='repositories'>Open Repositories</LinkTo>.</p>{{/unless}}
      <f.Field
        @for='repository'
        @control='select'
        @label='Repository'
        @options={{@options}}
        @storeKey={{true}}
        @placeholder='Choose a repository'
        @required={{true}}
      />
      <f.Field @for='title' @label='Title' @required={{true}} @maxLength={{this.titleLimit}} />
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
    </Form>
  </template>
}

export default class NewWorkItem extends Component {
  @service declare reads: Reads;
  private readonly repositoryRead: ReturnType<Reads['repositories']>;
  private readonly teamRead: ReturnType<Reads['teams']>;

  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.repositoryRead = this.reads.repositories(this);
    this.teamRead = this.reads.teams(this);
  }

  get repositoryChoices() {
    const repositories = this.repositoryRead.data?.repositories;
    const teams = this.teamRead.data?.teams;
    if (!repositories || !teams) {
      return undefined;
    }
    const options = repositories.map((repository) => {
      const problem = repositoryProblem(repository, teams);
      const team = repository.team_name ? ` — ${repository.team_name}` : '';
      return {
        id: repository.id,
        label: repository.name + team + (problem ? ` (${problem})` : ''),
        disabled: !!problem,
      };
    });
    return { options };
  }

  get loadFailed() {
    return this.repositoryRead.isError || this.teamRead.isError;
  }
  loadRepositories = () => Promise.all([this.repositoryRead.refetch(), this.teamRead.refetch()]);

  <template>
    <div class='conversation-workspace'>
      <section class='conversation-main' aria-label='New work item workspace'>
        <header class='workspace-header'>
          <Breadcrumb @section='Work items' @route='work-items' @title='New work item' />
        </header>
        <div class='new-work-item-body'>
          {{#let this.repositoryChoices as |choices|}}
            {{#if choices}}
              <WorkItemForm @options={{choices.options}} />
            {{else}}
              <div class='work-creation-form'>
                <h1>New work item</h1>
                {{#if this.loadFailed}}
                  <p class='form-errors' role='alert'>Repositories could not be loaded.</p>
                  <button
                    class='button secondary'
                    type='button'
                    {{on 'click' this.loadRepositories}}
                  >Retry</button>
                {{else}}
                  <Loading @label='Loading repositories' />
                {{/if}}
              </div>
            {{/if}}
          {{/let}}
        </div>
      </section>
    </div>
  </template>
}
