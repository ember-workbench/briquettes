import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { fn, hash } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import type RouterService from '@ember/routing/router-service';
import Page from '@ember-joinery/ember/components/page';
import Card from '@ember-joinery/ember/components/card';
import Avatar from '@ember-joinery/ember/components/avatar';
import ToggleGroup from '@ember-joinery/ember/components/toggle-group';
import { ArrowLeft, Plus, ExternalLink } from 'lucide';
import { api, ApiError } from '../api/client';
import type { components } from '../api/schema';
import type Reads from '../services/reads';
import { profileAppearance } from './agent-profile';
import { AgentReadiness, TeamStatus } from '../status';
import { modifier } from 'ember-modifier';
import {
  DirectorySearch,
  DirectoryCardAction,
  Loading,
  Failure,
  Modal,
  Icon,
  StatusPill,
  eq,
} from './ui';

type Team = components['schemas']['Team'];
type Agent = components['schemas']['AgentSummary'];
type Configuration = components['schemas']['TeamConfiguration'];
const appearance = (agent: Agent) => profileAppearance(agent.id, agent.name);
const status = (agent: Agent) =>
  agent.archived
    ? 'Archived'
    : (AgentReadiness.valueFor(agent.readiness) ?? AgentReadiness.Unknown).label;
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
  @tracked saving = false;
  @tracked error = '';
  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.query = this.reads.teams(this);
    this.agents = this.reads.agents(this);
  }
  get items() {
    return (this.query.data?.teams ?? []).filter(
      (t) =>
        t.archived === (this.filter === 'archived') &&
        [t.name, t.description].join(' ').toLowerCase().includes(this.search.trim().toLowerCase()),
    );
  }
  get candidates() {
    return (this.agents.data?.agents ?? []).filter((a) => !a.archived);
  }
  searchFor = (value: string) => {
    this.search = value;
  };
  chooseFilter = (value: string) => {
    if (value) this.filter = value;
  };
  change = (open: boolean) => {
    this.open = open;
    this.error = '';
  };
  show = () => this.change(true);
  create = async (event: SubmitEvent) => {
    event.preventDefault();
    if (this.saving) return;
    const form = new FormData(event.currentTarget as HTMLFormElement);
    this.saving = true;
    this.error = '';
    try {
      const team = await api.createTeam({
        name: String(form.get('name')),
        description: String(form.get('description')),
        foreman_id: String(form.get('foreman')),
      });
      this.change(false);
      await this.reads.refreshConfiguration();
      await this.router.transitionTo('team', team.id);
    } catch (error) {
      this.error = message(error);
    } finally {
      this.saving = false;
    }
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
            <g.Item @value='active'>Active</g.Item><g.Item @value='archived'>Archived</g.Item>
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
                      {{#each team.members as |agent|}}{{#let (appearance agent) as |a|}}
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
                      {{status agent}}</p>{{/each}}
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
      <form class='team-form' {{on 'submit' this.create}}>
        {{#if this.error}}<p role='alert'>{{this.error}}</p>{{/if}}
        <label>Name<input name='name' required maxlength='256' /></label>
        <label>Description<textarea name='description' maxlength='16384'></textarea></label>
        <label>Foreman<select name='foreman' required><option value=''>Select an Agent</option>
            {{#each this.candidates as |agent|}}<option
                value={{agent.id}}
              >{{agent.name}}</option>{{/each}}
          </select></label>
        <button class='button primary' type='submit' disabled={{this.saving}}>Create team</button>
      </form>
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
  @tracked saved = false;
  @tracked focusRequest = 0;
  focusAfterMembershipChange = modifier((element: HTMLButtonElement, [request]: [number]) => {
    if (request && !element.disabled) element.focus();
  });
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
    if (!open) this.dialog = '';
  };
  edit = () => {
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
    if (!team || this.saving) return;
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
  saveDetails = (event: SubmitEvent) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget as HTMLFormElement);
    void this.save({
      name: String(form.get('name')),
      description: String(form.get('description')),
    });
  };
  selectAgent = (id: string) => {
    const team = this.team;
    if (!team) return;
    if (this.dialog === 'add') void this.save({ expert_ids: [...team.expert_ids, id] });
    else if (this.replaceID === team.foreman_id) void this.save({ foreman_id: id });
    else
      void this.save({
        expert_ids: team.expert_ids.map((old) => (old === this.replaceID ? id : old)),
      });
  };
  makeForeman = (id: string) => {
    const team = this.team;
    if (team)
      void this.save({
        foreman_id: id,
        expert_ids: [team.foreman_id, ...team.expert_ids.filter((e) => e !== id)],
      });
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
              <LinkTo @route='teams' class='agent-back'><Icon @icon={{ArrowLeft}} @size={{16}} />All
                teams</LinkTo>
              <div class='team-heading'>
                <div><page.Title>{{team.name}}<span class='heading-period'>.</span></page.Title>
                  <page.Description>{{team.description}}</page.Description></div>
                <div class='team-controls'>
                  {{#if team.archived}}<button
                      type='button'
                      class='button secondary'
                      disabled={{this.saving}}
                      {{on 'click' this.restore}}
                    >Restore</button>
                  {{else}}<button
                      type='button'
                      class='button secondary'
                      disabled={{this.saving}}
                      {{on 'click' this.edit}}
                    >Edit details</button>
                    <button
                      type='button'
                      class='button secondary'
                      disabled={{this.saving}}
                      {{on 'click' this.archive}}
                    >Archive</button>
                  {{/if}}
                </div>
              </div>
              <div class='team-stats'>{{team.expert_ids.length}}
                Experts
                <LinkTo @route='repositories' @query={{hash team=team.id}}>{{team.repository_count}}
                  repositories ›</LinkTo>
              </div>
              {{#each team.feedback as |feedback|}}<p
                  class={{if feedback.error 'team-error' 'team-warning'}}
                >{{feedback.message}}</p>{{/each}}
              {{#if this.error}}<p role='alert'>{{this.error}}</p>{{/if}}
            </page.Header>
            <page.Body>
              <div class='team-heading member-heading'><h2>Team members</h2>
                {{#unless team.archived}}<button
                    id='add-team-agent'
                    {{this.focusAfterMembershipChange this.focusRequest}}
                    type='button'
                    class='button primary'
                    disabled={{this.saving}}
                    {{on 'click' this.add}}
                  ><Icon @icon={{Plus}} @size={{16}} />Add Agent</button>{{/unless}}
              </div>
              <div class='directory-grid team-member-grid'>
                {{#each team.members key='id' as |agent|}}{{#let
                    (appearance agent) (eq agent.id team.foreman_id)
                    as |a foreman|
                  }}
                    <Card
                      @name={{agent.id}}
                      class='directory-card team-member {{if foreman "team-foreman"}}'
                      as |c|
                    >
                      <c.Header>
                        <div class='directory-card-top'>
                          <Avatar
                            @size='lg'
                            class='agent-avatar avatar-{{a.color}}'
                            as |avatar|
                          ><avatar.Fallback>{{a.initial}}</avatar.Fallback></Avatar>
                          <StatusPill
                            @value={{if agent.archived 'archived' agent.readiness}}
                            @label={{status agent}}
                          />
                        </div>
                        <h2 {{c.title}}>{{a.label}}
                          {{#if foreman}}<span
                              class='foreman-designation'
                            >Foreman</span>{{/if}}</h2>
                        <c.Description>{{agent.description}}</c.Description>
                        <dl class='team-agent-detail'><dt>Harness</dt><dd>{{agent.harness}}</dd><dt
                          >Model</dt><dd>{{agent.model}}</dd></dl>
                        <LinkTo
                          @route='agent'
                          @model={{agent.id}}
                          target='_blank'
                          rel='noopener'
                          class='team-profile-link'
                        >View Agent profile <Icon @icon={{ExternalLink}} @size={{14}} /></LinkTo>
                      </c.Header>
                      {{#unless team.archived}}
                        <c.Footer class='team-member-actions'>
                          {{#unless foreman}}<button
                              class='button secondary'
                              type='button'
                              disabled={{this.saving}}
                              {{on 'click' (fn this.makeForeman agent.id)}}
                            >Make Foreman</button>{{/unless}}
                          <button
                            class='button secondary'
                            type='button'
                            disabled={{this.saving}}
                            {{on 'click' (fn this.replace agent.id)}}
                          >Replace Agent</button>
                          {{#unless foreman}}<button
                              class='button secondary team-remove'
                              type='button'
                              disabled={{this.saving}}
                              {{on 'click' (fn this.remove agent.id)}}
                            >Remove from team</button>{{/unless}}
                        </c.Footer>
                      {{/unless}}
                    </Card>
                  {{/let}}{{/each}}
              </div>
              {{#if this.saved}}<p class='team-saved' role='status'>✓ Saved</p>{{/if}}
            </page.Body>
            <Modal
              @open={{this.modalOpen}}
              @change={{this.change}}
              @title={{this.dialogTitle}}
              @description='Change the team configuration.'
            >
              {{#if this.error}}<p role='alert'>{{this.error}}</p>{{/if}}
              {{#if this.editing}}
                <form class='team-form' {{on 'submit' this.saveDetails}}>
                  <label>Name<input
                      name='name'
                      required
                      value={{team.name}}
                      maxlength='256'
                    /></label>
                  <label>Description<textarea
                      name='description'
                      maxlength='16384'
                    >{{team.description}}</textarea></label>
                  <button class='button primary' type='submit' disabled={{this.saving}}>Save details</button>
                </form>
              {{else if this.archiving}}
                <p>Remove all repository assignments before you archive this team.</p>
                <button
                  class='button secondary'
                  type='button'
                  disabled={{this.saving}}
                  {{on 'click' this.confirmArchive}}
                >Archive team</button>
              {{else if this.picker}}
                <DirectorySearch
                  @name='agent-picker'
                  @label='Search Agents'
                  @placeholder='Search Agents…'
                  @value={{this.search}}
                  @onValueChange={{this.searchFor}}
                />
                <div class='team-picker'>
                  {{#each this.candidates as |agent|}}<button
                      type='button'
                      class='button secondary'
                      disabled={{this.saving}}
                      {{on 'click' (fn this.selectAgent agent.id)}}
                    >{{agent.name}}</button>
                  {{else}}<p>No Agents found.</p>{{/each}}
                </div>
              {{/if}}
            </Modal>
          {{/if}}{{/let}}{{/if}}
    </Page>
  </template>
}
