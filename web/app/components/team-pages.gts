import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { LinkTo } from '@ember/routing';
import type RouterService from '@ember/routing/router-service';
import Page from '@ember-joinery/ember/components/page';
import Card from '@ember-joinery/ember/components/card';
import Avatar from '@ember-joinery/ember/components/avatar';
import ToggleGroup from '@ember-joinery/ember/components/toggle-group';
import { Plus } from 'lucide';
import { api, ApiError } from '../api/client';
import type { components } from '../api/schema';
import type Reads from '../services/reads';
import {
  TeamAgentPicker,
  TeamArchiveConfirmation,
  TeamDetailsForm,
  TeamEditorActions,
  TeamEditorMembers,
  TeamEditorSummary,
  teamAgentAppearance,
  teamAgentStatus,
  validateDetails,
  type TeamDetailsDraft,
} from './team-editor-sections';
import { AgentReadiness, TeamStatus } from '../status';
import { Form, pojoAdapter, type ErrorMap } from '@ember-formwright/ember';
import {
  DirectorySearch,
  DirectoryCardAction,
  Loading,
  Failure,
  Modal,
  Icon,
  PageBackLink,
  StatusPill,
} from './ui';

type Team = components['schemas']['Team'];
type Configuration = components['schemas']['TeamConfiguration'];
type TeamDraft = TeamDetailsDraft & { foreman_id: string | null };
const message = (error: unknown) =>
  error instanceof Error ? error.message : 'The change could not be saved.';
const teamStatus = (team: Team) =>
  team.archived
    ? TeamStatus.Archived
    : team.feedback.some((f) => f.error)
      ? TeamStatus.Attention
      : team.feedback.length
        ? TeamStatus.Warnings
        : TeamStatus.Ready;
const unavailable = (team: Team) =>
  team.members.filter((agent) => agent.archived || agent.readiness !== AgentReadiness.Ready.value);

export class TeamDirectory extends Component {
  @service declare reads: Reads;
  @service declare router: RouterService;
  readonly query;
  readonly agents;
  @tracked search = '';
  @tracked filter = 'active';
  @tracked open = false;
  @tracked draft: TeamDraft = { name: '', description: '', foreman_id: null };
  @tracked error = '';
  readonly adapter = {
    ...pojoAdapter,
    errorsFor: (_draft: TeamDraft, path: string) => (path === '' && this.error ? [this.error] : []),
  };
  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.query = this.reads.teams(this);
    this.agents = this.reads.agents(this);
  }
  get teams() {
    return this.query.data?.teams ?? [];
  }
  get activeCount() {
    return this.teams.filter((team) => !team.archived).length;
  }
  get archivedCount() {
    return this.teams.filter((team) => team.archived).length;
  }
  get items() {
    return this.teams.filter(
      (t) =>
        t.archived === (this.filter === 'archived') &&
        [t.name, t.description].join(' ').toLowerCase().includes(this.search.trim().toLowerCase()),
    );
  }
  get candidates() {
    return (this.agents.data?.agents ?? [])
      .filter((a) => !a.archived)
      .map((agent) => ({ id: agent.id, label: teamAgentAppearance(agent).label }));
  }
  searchFor = (value: string) => {
    this.search = value;
  };
  chooseFilter = (value: string) => {
    if (value) {
      this.filter = value;
    }
  };
  change = (open: boolean) => {
    this.open = open;
    this.error = '';
  };
  show = () => {
    this.draft = { name: '', description: '', foreman_id: null };
    this.change(true);
  };
  validate = (draft: TeamDraft): ErrorMap<TeamDraft> => ({
    ...validateDetails(draft),
    ...(!draft.foreman_id ? { foreman_id: ['Select a Foreman.'] } : {}),
  });
  clearError = () => {
    this.error = '';
  };
  failed = (error: unknown) => {
    this.error = message(error);
  };
  create = async (draft: TeamDraft) => {
    if (!draft.foreman_id) {
      return;
    }
    this.clearError();
    const team = await api.createTeam({ ...draft, foreman_id: draft.foreman_id });
    this.change(false);
    await this.reads.refreshConfiguration();
    await this.router.transitionTo('team', team.id);
  };
  <template>
    <Page class='page directory-page agent-page team-page' @name='teams' as |page|>
      <page.Header>
        <div class='team-heading'>
          <div><page.Title>Teams<span class='heading-period'>.</span></page.Title>
            <page.Description>Configure the Agents that work together on your repositories.</page.Description></div>
          <button type='button' class='button primary' {{on 'click' this.show}}><Icon
              @icon={{Plus}}
              @size={{16}}
            />New team</button>
        </div>
        <page.HeaderFooter class='directory-toolbar'>
          <ToggleGroup
            @type='single'
            @name='team-filter'
            @value={{this.filter}}
            @onValueChange={{this.chooseFilter}}
            class='directory-filters'
            aria-label='Filter teams'
            as |g|
          >
            <g.Item @value='active'>Active <span>{{this.activeCount}}</span></g.Item>
            <g.Item @value='archived'>Archived <span>{{this.archivedCount}}</span></g.Item>
          </ToggleGroup>
          <DirectorySearch
            @name='team-search'
            @label='Search teams'
            @placeholder='Search teams…'
            @value={{this.search}}
            @onValueChange={{this.searchFor}}
          />
        </page.HeaderFooter>
      </page.Header>
      <page.Body>
        {{#if this.query.isPending}}<Loading @label='Loading teams' />
        {{else if this.query.isError}}<Failure @retry={{this.query.refetch}} />
        {{else}}
          <div class='directory-grid'>
            {{#each this.items key='id' as |team|}}
              <Card class='directory-card agent-card' @name={{team.id}} as |c|>
                <c.Header>
                  <div class='directory-card-top'>
                    <div class='team-avatars'>
                      {{#each team.members as |agent|}}{{#let (teamAgentAppearance agent) as |a|}}
                          <Avatar
                            @size='lg'
                            class='agent-avatar avatar-{{a.color}}'
                            title={{agent.name}}
                            as |avatar|
                          ><avatar.Fallback>{{a.initial}}</avatar.Fallback></Avatar>
                        {{/let}}{{/each}}
                    </div>
                    <StatusPill @value={{teamStatus team}} />
                  </div>
                  <h2 {{c.title}}><LinkTo
                      @route='team'
                      @model={{team.id}}
                    >{{team.name}}</LinkTo></h2>
                  <c.Description>{{team.description}}</c.Description>
                  {{#each (unavailable team) as |agent|}}<p class='team-warning'>{{agent.name}}:
                      {{teamAgentStatus agent}}</p>{{/each}}
                  {{#each team.feedback as |feedback|}}<p
                      class={{if feedback.error 'team-error' 'team-warning'}}
                    >{{feedback.message}}</p>{{/each}}
                </c.Header>
                <c.Footer><span>{{team.members.length}}
                    Agents ·
                    {{team.repository_count}}
                    repositories</span><DirectoryCardAction @label='View team' /></c.Footer>
              </Card>
            {{else}}<div class='empty'><h2>No teams found</h2></div>{{/each}}
          </div>
        {{/if}}
      </page.Body>
    </Page>
    <Modal
      @open={{this.open}}
      @change={{this.change}}
      @title='New team'
      @description='Select a Foreman and name the team.'
    >
      <Form
        class='team-form'
        @name='new-team'
        @model={{this.draft}}
        @adapter={{this.adapter}}
        @validator={{this.validate}}
        @onSubmit={{this.create}}
        @failedSubmit={{this.failed}}
        @onChange={{this.clearError}}
        @resetOnDestroy={{false}}
        as |f|
      >
        <f.Errors class='form-errors' role='alert' />
        <f.Field @for='name' @label='Name' @required={{true}} @maxLength={{256}} />
        <f.Field @for='description' @control='textarea' @label='Description' @maxLength={{16384}} />
        <f.Field
          @for='foreman_id'
          @control='select'
          @label='Foreman'
          @placeholder='Select an Agent'
          @options={{this.candidates}}
          @storeKey={{true}}
          @required={{true}}
        />
        <button class='button primary' type='submit' disabled={{f.state.isSubmitting}}>Create team</button>
      </Form>
    </Modal>
  </template>
}

export class TeamEditor extends Component<{ Args: { id: string } }> {
  @service declare reads: Reads;
  readonly query;
  readonly agents;
  @tracked dialog = '';
  @tracked replaceID = '';
  @tracked search = '';
  @tracked saving = false;
  @tracked error = '';
  @tracked detailsDraft: TeamDetailsDraft = { name: '', description: '' };
  @tracked saved = false;
  @tracked focusRequest = 0;
  constructor(...args: ConstructorParameters<typeof Component<{ Args: { id: string } }>>) {
    super(...args);
    this.query = this.reads.team(this, this.args.id);
    this.agents = this.reads.agents(this);
  }
  get team() {
    return this.query.data;
  }
  get modalOpen() {
    return !!this.dialog;
  }
  get pageError() {
    return this.modalOpen ? '' : this.error;
  }
  get picker() {
    return this.dialog === 'add' || this.dialog === 'replace';
  }
  get dialogTitle() {
    return this.dialog === 'edit'
      ? 'Edit details'
      : this.dialog === 'archive'
        ? 'Archive team'
        : this.dialog === 'replace'
          ? 'Replace Agent'
          : 'Add Agent';
  }
  get dialogDescription() {
    switch (this.dialog) {
      case 'add':
        return 'Select an Agent to add as an Expert.';
      case 'replace':
        return 'Select an Agent to replace this team member.';
      case 'archive':
        return 'Archive this team when it is no longer needed.';
      default:
        return 'Edit the team name and description.';
    }
  }
  get editing() {
    return this.dialog === 'edit';
  }
  get archiving() {
    return this.dialog === 'archive';
  }
  get candidates() {
    const members = this.team?.members.map((a) => a.id) ?? [];
    const search = this.search.trim().toLowerCase();
    return (this.agents.data?.agents ?? []).filter(
      (a) =>
        !a.archived &&
        !members.includes(a.id) &&
        [a.name, a.description].join(' ').toLowerCase().includes(search),
    );
  }
  searchFor = (v: string) => {
    this.search = v;
  };
  change = (open: boolean) => {
    if (!open) {
      this.dialog = '';
    }
  };
  edit = () => {
    const team = this.team;
    if (!team) {
      return;
    }
    this.detailsDraft = { name: team.name, description: team.description };
    this.dialog = 'edit';
    this.error = '';
  };
  archive = () => {
    this.dialog = 'archive';
    this.error = '';
  };
  add = () => {
    this.dialog = 'add';
    this.search = '';
    this.error = '';
  };
  replace = (id: string) => {
    this.replaceID = id;
    this.dialog = 'replace';
    this.search = '';
    this.error = '';
  };
  save = async (changes: Partial<Configuration>) => {
    const team = this.team;
    if (!team || this.saving) {
      return;
    }
    this.saving = true;
    this.saved = false;
    this.error = '';
    try {
      await api.updateTeam(team.id, team.version, {
        name: team.name,
        description: team.description,
        foreman_id: team.foreman_id,
        expert_ids: team.expert_ids,
        archived: team.archived,
        ...changes,
      });
      await this.reads.refreshConfiguration();
      this.saved = true;
      this.saving = false;
      this.dialog = '';
    } catch (error) {
      this.error = message(error);
      if (error instanceof ApiError && error.status === 409) {
        this.dialog = '';
        await this.query.refetch();
      }
    } finally {
      this.saving = false;
      if (changes.foreman_id !== undefined || changes.expert_ids !== undefined) {
        this.focusRequest++;
      }
    }
  };
  clearError = () => {
    this.error = '';
  };
  failedDetails = (error: unknown) => {
    this.error = message(error);
  };
  saveDetails = async (draft: TeamDetailsDraft) => {
    await this.save(draft);
    if (this.error) {
      throw new Error(this.error);
    }
  };
  selectAgent = (id: string) => {
    const team = this.team;
    if (!team) {
      return;
    }
    if (this.dialog === 'add') {
      void this.save({ expert_ids: [...team.expert_ids, id] });
    } else if (this.replaceID === team.foreman_id) {
      void this.save({ foreman_id: id });
    } else {
      void this.save({
        expert_ids: team.expert_ids.map((old) => (old === this.replaceID ? id : old)),
      });
    }
  };
  makeForeman = (id: string) => {
    const team = this.team;
    if (team) {
      void this.save({
        foreman_id: id,
        expert_ids: [team.foreman_id, ...team.expert_ids.filter((e) => e !== id)],
      });
    }
  };
  remove = async (id: string) => {
    const team = this.team;
    if (team) {
      await this.save({ expert_ids: team.expert_ids.filter((e) => e !== id) });
    }
  };
  confirmArchive = () => {
    void this.save({ archived: true });
  };
  restore = () => {
    void this.save({ archived: false });
  };
  <template>
    <Page class='page directory-page agent-page team-page team-editor' @name='team' as |page|>
      {{#if this.query.isPending}}<Loading @label='Loading team' />
      {{else if this.query.isError}}<Failure @retry={{this.query.refetch}} />
      {{else}}{{#let this.team as |team|}}{{#if team}}
            <page.Header>
              <page.Nav>
                <PageBackLink @route='teams' @label='All teams' />
              </page.Nav>
              <div class='team-heading'>
                <div><page.Title>{{team.name}}<span class='heading-period'>.</span></page.Title>
                  <page.Description>{{team.description}}</page.Description></div>
                <TeamEditorActions
                  @archived={{team.archived}}
                  @saving={{this.saving}}
                  @restore={{this.restore}}
                  @edit={{this.edit}}
                  @archive={{this.archive}}
                />
              </div>
              <TeamEditorSummary @team={{team}} @error={{this.pageError}} />
            </page.Header>
            <page.Body>
              <TeamEditorMembers
                @team={{team}}
                @saving={{this.saving}}
                @saved={{this.saved}}
                @focusRequest={{this.focusRequest}}
                @add={{this.add}}
                @makeForeman={{this.makeForeman}}
                @replace={{this.replace}}
                @remove={{this.remove}}
              />
            </page.Body>
            <Modal
              @open={{this.modalOpen}}
              @change={{this.change}}
              @title={{this.dialogTitle}}
              @description={{this.dialogDescription}}
            >
              {{#if this.editing}}
                <TeamDetailsForm
                  @draft={{this.detailsDraft}}
                  @error={{this.error}}
                  @save={{this.saveDetails}}
                  @failed={{this.failedDetails}}
                  @clearError={{this.clearError}}
                />
              {{else if this.archiving}}
                <TeamArchiveConfirmation
                  @error={{this.error}}
                  @saving={{this.saving}}
                  @confirm={{this.confirmArchive}}
                />
              {{else if this.picker}}
                <TeamAgentPicker
                  @error={{this.error}}
                  @search={{this.search}}
                  @onSearch={{this.searchFor}}
                  @loading={{this.agents.isPending}}
                  @failed={{this.agents.isError}}
                  @retry={{this.agents.refetch}}
                  @candidates={{this.candidates}}
                  @saving={{this.saving}}
                  @select={{this.selectAgent}}
                />
              {{/if}}
            </Modal>
          {{/if}}{{/let}}{{/if}}
    </Page>
  </template>
}
