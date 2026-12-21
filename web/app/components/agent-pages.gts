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
import Badge from '@ember-joinery/ember/components/badge';
import Collapsible from '@ember-joinery/ember/components/collapsible';
import ToggleGroup from '@ember-joinery/ember/components/toggle-group';
import {
  ArrowLeft,
  ChevronRight,
  BookOpen,
  Wrench,
  Globe,
  Server,
  GitBranch,
  Info,
  AlertTriangle,
} from 'lucide';
import { profileAppearance } from './agent-profile';
import { AgentReadiness } from '../status';
import type Reads from '../services/reads';
import type { components } from '../api/schema';
import { ApiError } from '../api/client';
import {
  Loading,
  Failure,
  Icon,
  Markdown,
  DirectorySearch,
  DirectoryCardAction,
  StatusPill,
} from './ui';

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
const firstGroup = (index: number) => index === 0;
const destinationLabel = (count: number) => (count === 1 ? 'destination' : 'destinations');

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
          <aside class='agent-runtime' aria-label='Runtime and sections'>
            <h2 class='agent-section-heading'>Runtime</h2>
            <p class='agent-section-description'>Configured harness and model</p>
            <Card class='agent-runtime-card' as |c|><c.Content>
                <dl><div><dt>Harness</dt><dd>{{this.summary.harness}}{{#unless
                        @profile.harness_available
                      }}<small>Details unavailable</small>{{/unless}}</dd></div>
                  <div><dt>Provider</dt><dd>{{if
                        this.summary.provider
                        this.summary.provider
                        'Unavailable'
                      }}</dd></div>
                  <div><dt>Model</dt><dd>{{if
                        this.summary.model
                        this.summary.model
                        (if
                          @profile.configuration_available
                          'No primary model configured'
                          'Model details unavailable'
                        )
                      }}{{#if this.summary.model}}{{#unless @profile.model_available}}<small>Details
                            unavailable</small>{{/unless}}{{/if}}</dd></div>
                </dl>
                {{#each this.modelFeedback as |message|}}<p
                    class='agent-notice'
                    role='note'
                  >{{message}}</p>{{/each}}
              </c.Content></Card>
            <Card class='agent-jumps-card' as |c|><c.Header><h2 {{c.title}}>On this page</h2></c.Header><c.Content
              >
                <nav class='agent-shortcuts' aria-label='Profile sections'>
                  <a href='#agent-instructions'><Icon
                      @icon={{BookOpen}}
                      @size={{18}}
                    />Instructions<Icon @icon={{ChevronRight}} @size={{16}} /></a>
                  <a href='#agent-capabilities'><Icon
                      @icon={{Wrench}}
                      @size={{18}}
                    />Capabilities<Icon @icon={{ChevronRight}} @size={{16}} /></a>
                  <a href='#agent-network'><Icon @icon={{Globe}} @size={{18}} />Network access<Icon
                      @icon={{ChevronRight}}
                      @size={{16}}
                    /></a>
                </nav>
              </c.Content></Card>
          </aside>
          <div class='agent-document'>
            <section id='agent-instructions' tabindex='-1'>
              <h2 class='agent-section-heading'>System prompt</h2><p
                class='agent-section-description'
              >Current configured instructions</p>
              {{#unless @profile.configuration_available}}<p>Agent configuration unavailable.</p>
              {{else}}
                <Card @as='article' class='agent-reader' as |c|><c.Content>
                    {{#if @profile.instructions.library}}<p>System prompt:
                        {{@profile.instructions.library}}
                        /
                        {{@profile.instructions.key}}</p>{{/if}}
                    {{#if @profile.instructions.available}}<Markdown
                        @text={{@profile.instructions.body}}
                      />
                    {{else if @profile.instructions.library}}<p>Referenced instructions unavailable.</p>{{else}}<p
                      >No system instructions configured.</p>{{/if}}
                  </c.Content></Card>
                <h3 class='agent-supporting-heading'>Supporting prompts</h3><p
                  class='agent-section-description'
                >Additional prompt sources configured for this Agent</p>
                {{#each @profile.prompt_sources as |source|}}
                  <Collapsible class='agent-disclosure' @name={{source.name}} as |d|>
                    <d.Trigger><Icon @icon={{BookOpen}} @size={{18}} /><span
                        class='agent-group-name'
                      >{{source.name}}{{#if source.alias}} · {{source.alias}}{{/if}}</span><Icon
                        @icon={{ChevronRight}}
                        @size={{18}}
                      /></d.Trigger>
                    <d.Content>
                      {{#unless source.available}}<p>Library details unavailable.</p>{{else}}
                        {{#each source.entries as |entry|}}<article class='agent-reader'>{{#if
                              entry.key
                            }}<h4>{{entry.key}}</h4>{{/if}}<Markdown
                              @text={{entry.body}}
                            /></article>{{else}}<p>No current entries in this library.</p>{{/each}}
                      {{/unless}}
                    </d.Content>
                  </Collapsible>
                {{else}}<p>No supporting prompt sources configured.</p>{{/each}}
              {{/unless}}
              <p class='agent-context-note'>Supporting sources can change; this is not a historical
                execution prompt.</p>
            </section>
            <section id='agent-capabilities' tabindex='-1'>
              <h2 class='sr-only'>Capabilities</h2>
              {{#unless @profile.configuration_available}}<p>Agent configuration unavailable.
                  Configured skills, tools and subagents cannot be determined.</p>
              {{else}}
                <h3>Skills</h3><p class='agent-section-description'>Configured skills</p>
                <div class='agent-skills'>{{#each @profile.skills as |skill|}}<Badge
                      @variant='outline'
                    >{{skill}}</Badge>{{else}}<p>No skills configured.</p>{{/each}}</div>
                <h3 class='agent-tools-heading'>Tools</h3><p
                  class='agent-section-description'
                >Configured tool access by server</p>
                {{#each @profile.tool_servers as |server index|}}
                  <Collapsible
                    class='agent-disclosure'
                    @name={{server.name}}
                    @defaultOpen={{firstGroup index}}
                    as |d|
                  >
                    <d.Trigger><Icon @icon={{Server}} @size={{18}} /><span
                        class='agent-group-name'
                      >{{server.name}}</span><span class='agent-group-count'>{{if
                          server.all_tools
                          'All tools'
                          server.tools.length
                        }}{{#unless server.all_tools}} selected{{/unless}}</span><Icon
                        @icon={{ChevronRight}}
                        @size={{18}}
                      /></d.Trigger>
                    <d.Content><div class='agent-group-context'><p>{{if
                            server.require_approval
                            'Approval required'
                            'No approval configured'
                          }}</p>
                        {{#if server.all_tools}}<p>All current and future tools are selected.</p>{{else}}<p
                          >Only explicitly selected tools are configured.</p>{{/if}}
                        {{#unless server.available}}<p>Server discovery unavailable. Declared
                            selections are retained.</p>{{/unless}}
                      </div>{{#each server.tools as |tool|}}<article class='agent-detail-row'><Icon
                            @icon={{Wrench}}
                            @size={{18}}
                          /><div class='agent-item-info'><strong>{{tool.name}}</strong><p>{{if
                                tool.description
                                tool.description
                                (if
                                  tool.available
                                  'No description advertised.'
                                  'Tool details unavailable.'
                                )
                              }}</p></div>{{#if server.require_approval}}<Badge
                              class='agent-approval'
                              @variant='outline'
                            >{{if
                                server.require_approval
                                'Approval required'
                                'No approval configured'
                              }}</Badge>{{/if}}</article>
                      {{else}}<p>{{if
                            server.available
                            'No current tools advertised.'
                            'Current tool advertisements unavailable.'
                          }}</p>{{/each}}
                    </d.Content>
                  </Collapsible>
                {{else}}<p>No tool servers configured.</p>{{/each}}
                <p class='agent-context-note'>Configured access. Effective session access is
                  determined by the harness. Skill contents and installation status are not
                  available.</p><h3 class='agent-tools-heading'>Subagents</h3>
                {{#each @profile.subagents as |subagent|}}<article
                    class='agent-detail-row agent-subagent'
                  ><Icon @icon={{GitBranch}} @size={{18}} /><div class='agent-item-info'><strong
                      >{{subagent.alias}}</strong><p>{{subagent.target}}
                        ·
                        {{subagent.mode}}{{#unless subagent.available}}
                          · Details unavailable{{/unless}}</p></div></article>{{else}}<p>No
                    subagents configured.</p>{{/each}}
              {{/unless}}
            </section>
            <section id='agent-network' tabindex='-1'>
              <h2>Network policies</h2><p class='agent-section-description'>Additional network
                access explicitly configured for this Agent.</p>
              {{#each this.networkFeedback as |message|}}<div
                  class='agent-notice'
                  role='note'
                >{{message}}</div>{{/each}}
              {{#each @profile.network_policies as |policy|}}
                <Collapsible
                  class='agent-disclosure'
                  @name={{policy.name}}
                  @defaultOpen={{true}}
                  as |d|
                >
                  <d.Trigger aria-label={{policy.name}}><Icon @icon={{Globe}} @size={{18}} /><span
                      class='agent-group-name'
                    >{{policy.name}}</span><span
                      class='agent-group-count'
                    >{{policy.destinations.length}}
                      {{destinationLabel policy.destinations.length}}</span><Icon
                      @icon={{ChevronRight}}
                      @size={{18}}
                    /></d.Trigger>
                  <d.Content>
                    {{#unless policy.available}}<p>Policy details unavailable. The declared
                        additional grant is retained.</p>
                    {{else}}
                      {{#each policy.destinations as |destination|}}<article
                          class='agent-detail-row agent-network-row'
                        ><div class='agent-item-info'><strong>{{destination.origin}}</strong><p>Rule
                              headers:
                              {{#each destination.headers as |header|}}<Badge
                                  @variant='outline'
                                >{{header}}</Badge>
                              {{else}}No header rules{{/each}}</p></div></article>
                      {{else}}<p>No destinations available.</p>{{/each}}
                    {{/unless}}
                  </d.Content>
                </Collapsible>
              {{else}}<p>No additional network policies configured.</p>{{/each}}<p
                class='agent-context-note'
              >These grants do not describe all effective session access.</p>
            </section>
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
