import Component from '@glimmer/component';
import { fn, hash } from '@ember/helper';
import { on } from '@ember/modifier';
import { modifier } from 'ember-modifier';
import { LinkTo } from '@ember/routing';
import { Form, pojoAdapter, type ErrorMap } from '@ember-formwright/ember';
import Avatar from '@ember-joinery/ember/components/avatar';
import Card from '@ember-joinery/ember/components/card';
import { ChevronRight, Plus } from 'lucide';
import type { components } from '../api/schema';
import { AgentReadiness } from '../status';
import { profileAppearance } from './agent-profile';
import { DirectorySearch, Failure, Icon, Loading, StatusPill, FormError, eq } from './ui';

type Agent = components['schemas']['AgentSummary'];
type Team = components['schemas']['Team'];
export type TeamDetailsDraft = { name: string; description: string };

export const validateDetails = (draft: TeamDetailsDraft): ErrorMap<TeamDetailsDraft> =>
  draft.name.trim() ? {} : { name: ['Enter a team name.'] };
export const teamAgentAppearance = (agent: Agent) => profileAppearance(agent.id, agent.name);
export const teamAgentStatus = (agent: Agent) =>
  agent.archived
    ? 'Archived'
    : (AgentReadiness.valueFor(agent.readiness) ?? AgentReadiness.Unknown).label;

export class TeamMemberCard extends Component<{
  Args: {
    agent: Agent;
    foreman: boolean;
    archived: boolean;
    saving: boolean;
    makeForeman: (id: string) => void;
    replace: (id: string) => void;
    remove: (id: string) => Promise<void>;
  };
}> {
  get appearance() {
    return teamAgentAppearance(this.args.agent);
  }

  get statusLabel() {
    return teamAgentStatus(this.args.agent);
  }

  <template>
    <Card
      @name={{@agent.id}}
      class='directory-card team-member {{if @foreman "team-foreman"}}'
      as |c|
    >
      <c.Header>
        <div class='directory-card-top'>
          <Avatar
            @size='lg'
            class='agent-avatar avatar-{{this.appearance.color}}'
            as |avatar|
          ><avatar.Fallback>{{this.appearance.initial}}</avatar.Fallback></Avatar>
          <StatusPill
            @value={{if @agent.archived 'archived' @agent.readiness}}
            @label={{this.statusLabel}}
          />
        </div>
        <h2 {{c.title}}>{{this.appearance.label}}
          {{#if @foreman}}<span class='foreman-designation'>Foreman</span>{{/if}}</h2>
        <c.Description>{{@agent.description}}</c.Description>
        <dl class='team-agent-detail'><dt>Harness</dt><dd>{{@agent.harness}}</dd><dt>Model</dt><dd
          >{{@agent.model}}</dd></dl>
        <LinkTo @route='agent' @model={{@agent.id}} class='team-profile-link'>View Agent profile
          <Icon @icon={{ChevronRight}} @size={{14}} /></LinkTo>
      </c.Header>
      {{#unless @archived}}
        <c.Footer class='team-member-actions'>
          {{#unless @foreman}}<button
              class='button secondary'
              type='button'
              disabled={{@saving}}
              {{on 'click' (fn @makeForeman @agent.id)}}
            >Make Foreman</button>{{/unless}}
          <button
            class='button secondary'
            type='button'
            disabled={{@saving}}
            {{on 'click' (fn @replace @agent.id)}}
          >Replace Agent</button>
          {{#unless @foreman}}<button
              class='button secondary team-remove'
              type='button'
              disabled={{@saving}}
              {{on 'click' (fn @remove @agent.id)}}
            >Remove from team</button>{{/unless}}
        </c.Footer>
      {{/unless}}
    </Card>
  </template>
}

export class TeamDetailsForm extends Component<{
  Args: {
    draft: TeamDetailsDraft;
    error: string;
    save: (draft: TeamDetailsDraft) => Promise<void>;
    failed: (error: unknown) => void;
    clearError: () => void;
  };
}> {
  readonly validateDetails = validateDetails;
  readonly adapter = {
    ...pojoAdapter,
    errorsFor: (_draft: TeamDetailsDraft, path: string) =>
      path === '' && this.args.error ? [this.args.error] : [],
  };

  <template>
    <Form
      class='team-form'
      @name='edit-team'
      @model={{@draft}}
      @adapter={{this.adapter}}
      @validator={{this.validateDetails}}
      @onSubmit={{@save}}
      @failedSubmit={{@failed}}
      @onChange={{@clearError}}
      @resetOnDestroy={{false}}
      as |f|
    >
      <f.Errors class='form-errors' role='alert' />
      <f.Field @for='name' @label='Name' @required={{true}} @maxLength={{256}} />
      <f.Field @for='description' @control='textarea' @label='Description' @maxLength={{16384}} />
      <button class='button primary' type='submit' disabled={{f.state.isSubmitting}}>Save details</button>
    </Form>
  </template>
}

export class TeamAgentPicker extends Component<{
  Args: {
    error: string;
    search: string;
    onSearch: (value: string) => void;
    loading: boolean;
    failed: boolean;
    retry: () => unknown;
    candidates: Agent[];
    saving: boolean;
    select: (id: string) => void;
  };
}> {
  <template>
    {{#if @error}}<FormError @message={{@error}} />{{/if}}
    <div class='team-picker'>
      <DirectorySearch
        @name='agent-picker'
        @label='Search Agents'
        @placeholder='Search Agents…'
        @value={{@search}}
        @onValueChange={{@onSearch}}
      />
      <div class='team-picker-results'>
        {{#if @loading}}
          <Loading @label='Loading Agents' />
        {{else if @failed}}
          <Failure @retry={{@retry}} />
        {{else}}
          {{#each @candidates key='id' as |agent|}}
            {{#let (teamAgentAppearance agent) as |a|}}
              <button
                type='button'
                class='team-agent-option'
                disabled={{@saving}}
                aria-labelledby='agent-option-{{agent.id}}'
                aria-describedby='agent-option-status-{{agent.id}} agent-option-details-{{agent.id}} agent-option-runtime-{{agent.id}}'
                {{on 'click' (fn @select agent.id)}}
              >
                <Avatar
                  @size='lg'
                  class='agent-avatar avatar-{{a.color}}'
                  aria-hidden='true'
                  as |avatar|
                ><avatar.Fallback>{{a.initial}}</avatar.Fallback></Avatar>
                <span class='team-agent-option-content'>
                  <span class='team-agent-option-heading'>
                    <strong id='agent-option-{{agent.id}}'>{{a.label}}</strong>
                    <span id='agent-option-status-{{agent.id}}'><StatusPill
                        @value={{agent.readiness}}
                        @label={{teamAgentStatus agent}}
                      /></span>
                  </span>
                  <span
                    class='team-agent-option-description'
                    id='agent-option-details-{{agent.id}}'
                  >{{agent.description}}</span>
                  <span class='team-agent-option-runtime' id='agent-option-runtime-{{agent.id}}'>
                    <span><span class='team-agent-option-label'>Harness</span>
                      {{agent.harness}}</span>
                    <span><span class='team-agent-option-label'>Model</span>
                      {{agent.model}}</span>
                  </span>
                </span>
                <Icon @icon={{ChevronRight}} @size={{16}} class='team-agent-option-arrow' />
              </button>
            {{/let}}
          {{else}}<p class='team-picker-empty' role='status'>No Agents found.</p>{{/each}}
        {{/if}}
      </div>
    </div>
  </template>
}

export class TeamEditorActions extends Component<{
  Args: {
    archived: boolean;
    saving: boolean;
    restore: () => void;
    edit: () => void;
    archive: () => void;
  };
}> {
  <template>
    <div class='team-controls'>
      {{#if @archived}}<button
          type='button'
          class='button secondary'
          disabled={{@saving}}
          {{on 'click' @restore}}
        >Restore</button>
      {{else}}<button
          type='button'
          class='button secondary'
          disabled={{@saving}}
          {{on 'click' @edit}}
        >Edit details</button>
        <button
          type='button'
          class='button secondary'
          disabled={{@saving}}
          {{on 'click' @archive}}
        >Archive</button>
      {{/if}}
    </div>
  </template>
}

export class TeamEditorSummary extends Component<{
  Args: {
    team: Team;
    error: string;
  };
}> {
  <template>
    <div class='team-stats'>{{@team.expert_ids.length}}
      Experts
      <LinkTo @route='repositories' @query={{hash team=@team.id}}>{{@team.repository_count}}
        repositories ›</LinkTo>
    </div>
    {{#each @team.feedback as |feedback|}}<p
        class={{if feedback.error 'team-error' 'team-warning'}}
      >{{feedback.message}}</p>{{/each}}
    {{#if @error}}<FormError @message={{@error}} />{{/if}}
  </template>
}

export class TeamEditorMembers extends Component<{
  Args: {
    team: Team;
    saving: boolean;
    saved: boolean;
    focusRequest: number;
    add: () => void;
    makeForeman: (id: string) => void;
    replace: (id: string) => void;
    remove: (id: string) => Promise<void>;
  };
}> {
  focusAfterMembershipChange = modifier((element: HTMLButtonElement, [request]: [number]) => {
    if (request && !element.disabled) {
      element.focus();
    }
  });

  <template>
    <div class='team-heading member-heading'><h2>Team members</h2>
      {{#unless @team.archived}}<button
          id='add-team-agent'
          {{this.focusAfterMembershipChange @focusRequest}}
          type='button'
          class='button primary'
          disabled={{@saving}}
          {{on 'click' @add}}
        ><Icon @icon={{Plus}} @size={{16}} />Add Agent</button>{{/unless}}
    </div>
    <div class='directory-grid team-member-grid'>
      {{#each @team.members key='id' as |agent|}}
        <TeamMemberCard
          @agent={{agent}}
          @foreman={{eq agent.id @team.foreman_id}}
          @archived={{@team.archived}}
          @saving={{@saving}}
          @makeForeman={{@makeForeman}}
          @replace={{@replace}}
          @remove={{@remove}}
        />
      {{/each}}
    </div>
    {{#if @saved}}<p class='team-saved' role='status'>✓ Saved</p>{{/if}}
  </template>
}

export class TeamArchiveConfirmation extends Component<{
  Args: {
    error: string;
    saving: boolean;
    confirm: () => void;
  };
}> {
  <template>
    {{#if @error}}<FormError @message={{@error}} />{{/if}}
    <p>Remove all repository assignments before you archive this team.</p>
    <button
      class='button secondary'
      type='button'
      disabled={{@saving}}
      {{on 'click' @confirm}}
    >Archive team</button>
  </template>
}
