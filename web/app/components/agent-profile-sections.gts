import Component from '@glimmer/component';
import Card from '@ember-joinery/ember/components/card';
import Badge from '@ember-joinery/ember/components/badge';
import Collapsible from '@ember-joinery/ember/components/collapsible';
import { BookOpen, ChevronRight, GitBranch, Globe, Server, Wrench } from 'lucide';
import type { components } from '../api/schema';
import { Icon, Markdown } from './ui';

type AgentProfile = components['schemas']['AgentProfile'];
type ToolServer = AgentProfile['tool_servers'][number];

const firstGroup = (index: number) => index === 0;
const destinationLabel = (count: number) => (count === 1 ? 'destination' : 'destinations');

export class ProfileRuntime extends Component<{
  Args: { profile: AgentProfile; feedback: string[] };
}> {
  get summary() {
    return this.args.profile.summary;
  }

  get providerName() {
    return this.summary.provider || 'Unavailable';
  }

  get modelName() {
    if (this.summary.model) {
      return this.summary.model;
    }
    return this.args.profile.configuration_available
      ? 'No primary model configured'
      : 'Model details unavailable';
  }

  get modelDetailsUnavailable() {
    return Boolean(this.summary.model) && !this.args.profile.model_available;
  }

  <template>
    <aside class='agent-runtime' aria-label='Runtime and sections'>
      <h2 class='agent-section-heading'>Runtime</h2>
      <p class='agent-section-description'>Configured harness and model</p>
      <Card class='agent-runtime-card' as |c|><c.Content>
          <dl><div><dt>Harness</dt><dd>{{this.summary.harness}}{{#unless
                  @profile.harness_available
                }}<small>Details unavailable</small>{{/unless}}</dd></div>
            <div><dt>Provider</dt><dd>{{this.providerName}}</dd></div>
            <div><dt>Model</dt><dd>{{this.modelName}}{{#if this.modelDetailsUnavailable}}<small
                  >Details unavailable</small>{{/if}}</dd></div>
          </dl>
          {{#each @feedback as |message|}}<p
              class='agent-notice'
              role='note'
            >{{message}}</p>{{/each}}
        </c.Content></Card>
      <Card class='agent-jumps-card' as |c|><c.Header><h2 {{c.title}}>On this page</h2></c.Header><c.Content
        >
          <nav class='agent-shortcuts' aria-label='Profile sections'>
            <a href='#agent-instructions'><Icon @icon={{BookOpen}} @size={{18}} />Instructions<Icon
                @icon={{ChevronRight}}
                @size={{16}}
              /></a>
            <a href='#agent-capabilities'><Icon @icon={{Wrench}} @size={{18}} />Capabilities<Icon
                @icon={{ChevronRight}}
                @size={{16}}
              /></a>
            <a href='#agent-network'><Icon @icon={{Globe}} @size={{18}} />Network access<Icon
                @icon={{ChevronRight}}
                @size={{16}}
              /></a>
          </nav>
        </c.Content></Card>
    </aside>
  </template>
}

class SupportingPrompt extends Component<{
  Args: { source: AgentProfile['prompt_sources'][number] };
}> {
  <template>
    <Collapsible class='agent-disclosure' @name={{@source.name}} as |d|>
      <d.Trigger><Icon @icon={{BookOpen}} @size={{18}} /><span
          class='agent-group-name'
        >{{@source.name}}{{#if @source.alias}} · {{@source.alias}}{{/if}}</span><Icon
          @icon={{ChevronRight}}
          @size={{18}}
        /></d.Trigger>
      <d.Content>
        {{#unless @source.available}}<p>Library details unavailable.</p>{{else}}
          {{#each @source.entries as |entry|}}<article class='agent-reader'>{{#if entry.key}}<h4
                >{{entry.key}}</h4>{{/if}}<Markdown @text={{entry.body}} /></article>{{else}}<p>No
              current entries in this library.</p>{{/each}}
        {{/unless}}
      </d.Content>
    </Collapsible>
  </template>
}

export class ProfileInstructions extends Component<{ Args: { profile: AgentProfile } }> {
  <template>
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
            {{#if @profile.instructions.available}}<Markdown @text={{@profile.instructions.body}} />
            {{else if @profile.instructions.library}}<p>Referenced instructions unavailable.</p>{{else}}<p
              >No system instructions configured.</p>{{/if}}
          </c.Content></Card>
        <h3 class='agent-supporting-heading'>Supporting prompts</h3><p
          class='agent-section-description'
        >Additional prompt sources configured for this Agent</p>
        {{#each @profile.prompt_sources as |source|}}
          <SupportingPrompt @source={{source}} />
        {{else}}<p>No supporting prompt sources configured.</p>{{/each}}
      {{/unless}}
      <p class='agent-context-note'>Supporting sources can change; this is not a historical
        execution prompt.</p>
    </section>
  </template>
}

class ProfileTool extends Component<{
  Args: { tool: ToolServer['tools'][number]; approvalRequired: boolean };
}> {
  <template>
    <article class='agent-detail-row'><Icon @icon={{Wrench}} @size={{18}} /><div
        class='agent-item-info'
      ><strong>{{@tool.name}}</strong><p>{{if
            @tool.description
            @tool.description
            (if @tool.available 'No description advertised.' 'Tool details unavailable.')
          }}</p></div>{{#if @approvalRequired}}<Badge
          class='agent-approval'
          @variant='outline'
        >Approval required</Badge>{{/if}}</article>
  </template>
}

class ProfileToolServer extends Component<{ Args: { server: ToolServer; defaultOpen: boolean } }> {
  get toolCount() {
    const server = this.args.server;
    return server.all_tools ? 'All tools' : `${server.tools.length} selected`;
  }
  <template>
    <Collapsible
      class='agent-disclosure'
      @name={{@server.name}}
      @defaultOpen={{@defaultOpen}}
      as |d|
    >
      <d.Trigger><Icon @icon={{Server}} @size={{18}} /><span
          class='agent-group-name'
        >{{@server.name}}</span><span class='agent-group-count'>{{this.toolCount}}</span><Icon
          @icon={{ChevronRight}}
          @size={{18}}
        /></d.Trigger>
      <d.Content><div class='agent-group-context'><p>{{if
              @server.require_approval
              'Approval required'
              'No approval configured'
            }}</p>
          {{#if @server.all_tools}}<p>All current and future tools are selected.</p>{{else}}<p>Only
              explicitly selected tools are configured.</p>{{/if}}
          {{#unless @server.available}}<p>Server discovery unavailable. Declared selections are
              retained.</p>{{/unless}}
        </div>{{#each @server.tools as |tool|}}<ProfileTool
            @tool={{tool}}
            @approvalRequired={{@server.require_approval}}
          />
        {{else}}<p>{{if
              @server.available
              'No current tools advertised.'
              'Current tool advertisements unavailable.'
            }}</p>{{/each}}
      </d.Content>
    </Collapsible>
  </template>
}

export class ProfileCapabilities extends Component<{ Args: { profile: AgentProfile } }> {
  <template>
    <section id='agent-capabilities' tabindex='-1'>
      <h2 class='sr-only'>Capabilities</h2>
      {{#unless @profile.configuration_available}}<p>Agent configuration unavailable. Configured
          skills, tools and subagents cannot be determined.</p>
      {{else}}
        <h3>Skills</h3><p class='agent-section-description'>Configured skills</p>
        <div class='agent-skills'>{{#each @profile.skills as |skill|}}<Badge
              @variant='outline'
            >{{skill}}</Badge>{{else}}<p>No skills configured.</p>{{/each}}</div>
        <h3 class='agent-tools-heading'>Tools</h3><p class='agent-section-description'>Configured
          tool access by server</p>
        {{#each @profile.tool_servers as |server index|}}
          <ProfileToolServer @server={{server}} @defaultOpen={{firstGroup index}} />
        {{else}}<p>No tool servers configured.</p>{{/each}}
        <p class='agent-context-note'>Configured access. Effective session access is determined by
          the harness. Skill contents and installation status are not available.</p><h3
          class='agent-tools-heading'
        >Subagents</h3>
        {{#each @profile.subagents as |subagent|}}<article
            class='agent-detail-row agent-subagent'
          ><Icon @icon={{GitBranch}} @size={{18}} /><div class='agent-item-info'><strong
              >{{subagent.alias}}</strong><p>{{subagent.target}}
                ·
                {{subagent.mode}}{{#unless subagent.available}}
                  · Details unavailable{{/unless}}</p></div></article>{{else}}<p>No subagents
            configured.</p>{{/each}}
      {{/unless}}
    </section>
  </template>
}

class NetworkPolicy extends Component<{
  Args: { policy: AgentProfile['network_policies'][number] };
}> {
  <template>
    <Collapsible class='agent-disclosure' @name={{@policy.name}} @defaultOpen={{true}} as |d|>
      <d.Trigger aria-label={{@policy.name}}><Icon @icon={{Globe}} @size={{18}} /><span
          class='agent-group-name'
        >{{@policy.name}}</span><span class='agent-group-count'>{{@policy.destinations.length}}
          {{destinationLabel @policy.destinations.length}}</span><Icon
          @icon={{ChevronRight}}
          @size={{18}}
        /></d.Trigger>
      <d.Content>
        {{#unless @policy.available}}<p>Policy details unavailable. The declared additional grant is
            retained.</p>
        {{else}}
          {{#each @policy.destinations as |destination|}}<article
              class='agent-detail-row agent-network-row'
            ><div class='agent-item-info'><strong>{{destination.origin}}</strong><p>Rule headers:
                  {{#each destination.headers as |header|}}<Badge
                      @variant='outline'
                    >{{header}}</Badge>
                  {{else}}No header rules{{/each}}</p></div></article>
          {{else}}<p>No destinations available.</p>{{/each}}
        {{/unless}}
      </d.Content>
    </Collapsible>
  </template>
}

export class ProfileNetwork extends Component<{
  Args: { profile: AgentProfile; feedback: string[] };
}> {
  <template>
    <section id='agent-network' tabindex='-1'>
      <h2>Network policies</h2><p class='agent-section-description'>Additional network access
        explicitly configured for this Agent.</p>
      {{#each @feedback as |message|}}<div
          class='agent-notice'
          role='note'
        >{{message}}</div>{{/each}}
      {{#each @profile.network_policies as |policy|}}
        <NetworkPolicy @policy={{policy}} />
      {{else}}<p>No additional network policies configured.</p>{{/each}}<p
        class='agent-context-note'
      >These grants do not describe all effective session access.</p>
    </section>
  </template>
}
