import Component from '@glimmer/component';
import { tracked } from '@glimmer/tracking';
import { service } from '@ember/service';
import { on } from '@ember/modifier';
import { array } from '@ember/helper';
import { LinkTo } from '@ember/routing';
import Page from '@ember-joinery/ember/components/page';
import { asButton } from '@ember-joinery/ember/components/button';
import Card from '@ember-joinery/ember/components/card';
import Avatar from '@ember-joinery/ember/components/avatar';
import ToggleGroup from '@ember-joinery/ember/components/toggle-group';
import { ArrowLeft, ChevronRight, Info, AlertTriangle } from 'lucide';
import { profileAppearance } from './agent-profile';
import {
  ProfileCapabilities,
  ProfileInstructions,
  ProfileNetwork,
  ProfileRuntime,
} from './agent-profile-sections';
import { AgentReadiness } from '../status';
import type Reads from '../services/reads';
import type { components } from '../api/schema';
import { ApiError } from '../api/client';
import { Loading, Failure, Icon, DirectorySearch, DirectoryCardAction, StatusPill } from './ui';

type AgentNotice = components['schemas']['AgentNotice'];
const NOTICE_MESSAGES: Record<AgentNotice, string> = {
  configuration_rejected: 'Agent configuration was rejected. Review the configured Agent.',
  dependencies_unresolved:
    'Some Agent dependencies are unavailable. Review the configured resources.',
  configuration_incompatible: 'Agent configuration is incompatible with its harness.',
  network_access_unconfirmed:
    'Additional network access could not be confirmed. Review network policies.',
  model_configuration_rejected: 'Model configuration was rejected. Review the configured model.',
  model_dependencies_unresolved: 'Some model dependencies are unavailable.',
  agent_health_unconfirmed: 'Some Agent health information is unconfirmed.',
  model_health_unconfirmed: 'Model configuration health is unconfirmed.',
  configuration_warning:
    'Agent configuration has warnings. Review it with your Workspace operator.',
};
const MODEL_NOTICES = new Set<AgentNotice>([
  'model_configuration_rejected',
  'model_dependencies_unresolved',
  'model_health_unconfirmed',
]);
const NETWORK_NOTICE: AgentNotice = 'network_access_unconfirmed';
const AgentBack = <template>
  <LinkTo class='agent-back' @route='agents' {{asButton variant='ghost' size='sm'}}><Icon
      @icon={{ArrowLeft}}
      @size={{16}}
    />All agents</LinkTo>
</template>;

export class AgentDirectory extends Component {
  @service declare reads: Reads;
  readonly query;
  constructor(...args: ConstructorParameters<typeof Component>) {
    super(...args);
    this.query = this.reads.agents(this);
  }
  @tracked search = '';
  @tracked archived = false;
  searchFor = (value: string) => {
    this.search = value;
  };
  chooseFilter = (value: string) => {
    if (value) this.archived = value === 'archived';
  };
  get filter() {
    return this.archived ? 'archived' : 'active';
  }
  get activeCount() {
    return (this.query.data?.agents ?? []).filter((a) => !a.archived).length;
  }
  get archivedCount() {
    return (this.query.data?.agents ?? []).filter((a) => a.archived).length;
  }
  get items() {
    const search = this.search.trim().toLowerCase();
    return (this.query.data?.agents ?? [])
      .map((s) => ({
        ...s,
        appearance: profileAppearance(s.id, s.name),
        status: (AgentReadiness.valueFor(s.readiness) ?? AgentReadiness.Unknown).label,
      }))
      .filter(
        (s) =>
          this.archived === s.archived &&
          [s.name, s.appearance.label, s.description, s.model, s.provider, s.harness]
            .join(' ')
            .toLowerCase()
            .includes(search),
      );
  }
  <template>
    <Page class='page directory-page agent-page' @name='agents' as |page|>
      <page.Header>
        <page.Title>Agents<span class='heading-period'>.</span></page.Title>
        <page.Description>Browse your deployed agents and explore their instructions and
          capabilities.</page.Description>
        <page.HeaderFooter class='directory-toolbar'>
          <ToggleGroup
            @type='single'
            @name='agent-filter'
            @value={{this.filter}}
            @onValueChange={{this.chooseFilter}}
            class='directory-filters'
            aria-label='Filter agents'
            as |g|
          >
            <g.Item @value='active'>Active <span>{{this.activeCount}}</span></g.Item>
            <g.Item @value='archived'>Archived <span>{{this.archivedCount}}</span></g.Item>
          </ToggleGroup>
          <DirectorySearch
            @name='agent-search'
            @label='Search agents'
            @placeholder='Search agents…'
            @value={{this.search}}
            @onValueChange={{this.searchFor}}
          />
        </page.HeaderFooter>
      </page.Header>
      <page.Body>
        {{#if this.query.isPending}}<Loading @label='Loading agents' />
        {{else if this.query.isError}}<Failure @retry={{this.query.refetch}} />
        {{else}}
          <div class='directory-grid'>
            {{#each this.items key='id' as |agent|}}
              <Card class='directory-card agent-card' @name={{agent.id}} as |c|>
                <c.Header>
                  <div class='directory-card-top'>
                    <Avatar
                      @size='lg'
                      class='agent-avatar avatar-{{agent.appearance.color}}'
                      as |a|
                    ><a.Fallback>{{agent.appearance.initial}}</a.Fallback></Avatar>
                    <StatusPill
                      @value={{if agent.archived 'archived' agent.readiness}}
                      @label={{if agent.archived 'Archived' agent.status}}
                    />
                  </div>
                  <h2 {{c.title}}><LinkTo
                      @route='agent'
                      @model={{agent.id}}
                    >{{agent.appearance.label}}</LinkTo></h2>
                  <c.Description>{{if
                      agent.description
                      agent.description
                      'Description unavailable'
                    }}</c.Description>
                </c.Header>
                <c.Footer><span>{{if
                      agent.model
                      agent.model
                      'Model unavailable'
                    }}</span><DirectoryCardAction @label='View profile' /></c.Footer>
              </Card>
            {{else}}<div class='empty'><h2>No agents found</h2><p>Try another search or check the
                  other filter. The catalogue may still be synchronizing.</p></div>{{/each}}
          </div>
        {{/if}}
      </page.Body>
    </Page>
  </template>
}

export class ProfileDocument extends Component<{
  Args: { profile: components['schemas']['AgentProfile'] };
}> {
  get summary() {
    return this.args.profile.summary;
  }
  get appearance() {
    return profileAppearance(this.summary.id, this.summary.name);
  }
  get status() {
    return (AgentReadiness.valueFor(this.summary.readiness) ?? AgentReadiness.Unknown).label;
  }
  get feedback() {
    return this.args.profile.notices
      .filter((notice) => !MODEL_NOTICES.has(notice) && notice !== NETWORK_NOTICE)
      .map((notice) => NOTICE_MESSAGES[notice]);
  }
  get networkFeedback() {
    return this.args.profile.notices
      .filter((notice) => notice === NETWORK_NOTICE)
      .map((notice) => NOTICE_MESSAGES[notice]);
  }
  get modelFeedback() {
    return this.args.profile.notices
      .filter((notice) => MODEL_NOTICES.has(notice))
      .map((notice) => NOTICE_MESSAGES[notice]);
  }
  get preparationFailed() {
    return this.summary.readiness === 'failed';
  }
  <template>
    <Page class='agent-profile-page' @name='agent-profile' as |page|>
      <page.Header class='agent-profile-heading'>
        <page.Nav class='agent-profile-nav'>
          <AgentBack />
        </page.Nav>
        <Avatar
          @size='lg'
          class='agent-avatar agent-avatar-large avatar-{{this.appearance.color}}'
          as |a|
        ><a.Fallback>{{this.appearance.initial}}</a.Fallback></Avatar>
        <page.Title @as='div' class='agent-title'><h1>{{this.appearance.label}}</h1><StatusPill
            @value={{this.summary.readiness}}
            @label={{this.status}}
          />{{#if this.summary.archived}}<StatusPill
              @value='archived'
              @label='Archived'
            />{{/if}}</page.Title>
        <page.Description @as='div' class='agent-profile-description'>
          <p class='deployed-name'>{{this.summary.name}}</p><p>{{if
              this.summary.description
              this.summary.description
              'Description unavailable'
            }}</p>
        </page.Description>
      </page.Header>
      <page.Body>
        {{#if this.summary.archived}}<div
            class='agent-notice agent-notice-neutral'
            role='note'
          ><Icon @icon={{Info}} @size={{18}} /><div><strong>This Agent is archived</strong><p>Linked
                configuration may have changed since it was last deployed.</p></div></div>{{/if}}
        {{#if this.preparationFailed}}<div class='agent-notice' role='note'><Icon
              @icon={{AlertTriangle}}
              @size={{18}}
            /><p>The current Agent revision could not be prepared.</p></div>{{/if}}
        {{#each this.feedback as |message|}}<div class='agent-notice' role='note'><Icon
              @icon={{AlertTriangle}}
              @size={{18}}
            /><p>{{message}}</p></div>{{/each}}
        {{#if @profile.previous_revision_prepared}}<div class='agent-notice' role='note'>A previous
            revision was prepared. Session availability is determined by the harness.</div>{{/if}}
        <div class='agent-profile-layout'>
          <ProfileRuntime @profile={{@profile}} @feedback={{this.modelFeedback}} />
          <div class='agent-document'>
            <ProfileInstructions @profile={{@profile}} />
            <ProfileCapabilities @profile={{@profile}} />
            <ProfileNetwork @profile={{@profile}} @feedback={{this.networkFeedback}} />
          </div>
        </div>
      </page.Body>
    </Page>
  </template>
}

class ProfileRead extends Component<{ Args: { id: string } }> {
  @service declare reads: Reads;
  readonly query;
  constructor(...args: ConstructorParameters<typeof Component<{ Args: { id: string } }>>) {
    super(...args);
    this.query = this.reads.agent(this, this.args.id);
  }
  get missing() {
    return this.query.error instanceof ApiError && this.query.error.status === 404;
  }
  <template>
    {{#if this.query.isPending}}<AgentBack /><Loading @label='Loading agent' />
    {{else if this.missing}}<AgentBack /><div class='empty'><h1>Agent not found</h1><p>This identity
          is not in the Workspace catalogue.</p></div>
    {{else if this.query.isError}}<AgentBack /><Failure @retry={{this.query.refetch}} />
    {{else if this.query.data}}<ProfileDocument @profile={{this.query.data}} />{{/if}}
  </template>
}
export class AgentProfile extends Component<{ Args: { id: string } }> {
  <template>
    <div class='page agent-page'>
      {{#each (array @id) key='@identity' as |id|}}<ProfileRead @id={{id}} />{{/each}}
    </div>
  </template>
}
