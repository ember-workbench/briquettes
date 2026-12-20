# Briquettes chart

Packages Briquettes, its foreman and four experts, their prompts and MCP bindings,
model configurations, named agent/sandbox worker pools, and a sandbox template.

Requires existing kagent and Substrate installations compatible with the versions
in [Chart.yaml](Chart.yaml), a dedicated PostgreSQL database, snapshot storage,
and the namespace-local Secrets referenced in values. Configure kagent to watch
the release namespace and Substrate to serve it and access its credentials/storage.
Worker namespace permissions must allow the configured Substrate worker runtime.

Use the [Flux example](../../examples/flux/briquettes.yaml) in your configuration
repository. Create the `briquettes` Kubernetes namespace through your existing
namespace management. Set the OCI source tag to a published release, and replace
the example repositories, model IDs, endpoints, and Secret references. Enable and
configure HTTPS routes for the browser and private machine origins. The two
services target distinct listeners in the Briquettes pod.

Each entry under `repositories` requires a `team` key. Use the bundled
`repository-delivery` team or add a named team under `teams` with a `name`,
`foreman` agent name, and optional `experts`. Each key under `experts` is the
deployed agent name. Its `description` guides delegation. Keep the coordinating
agent out of this map. An optional repository `sandbox` names a sandbox
template. Team agents and sandbox templates use the release namespace.

## Database

Set `briquettes.databaseUrlSecret.name` to a Secret in the release namespace.
Both containers read the PostgreSQL connection URI from the same Secret.
The key `briquettes.databaseUrlSecret.key` defaults to `uri`, as provided by
CloudNativePG application Secrets. Use a direct or
session-pooled connection with schema privileges. The chart runs
`briquettes migrate` in a `migrate` init container using the same image as Briquettes.
A PostgreSQL advisory lock serializes migrations when pods start together.
The server starts only after both Briquettes and River migrations succeed.
Check `kubectl logs <pod> -c migrate` if a pod stays in initialization.
Provisioning and backups remain external to the chart.

## Authentication

Set `briquettes.authentication.browserOrigin` to the browser HTTPS origin and set
`githubOrganization`, `githubTeam`, and `githubClientID`. Register
`/api/auth/github/callback` at that origin in the organization-owned GitHub App.
Approve the App's read-only **Members** organization permission on its
installation. Direct, active members of the configured team can sign in.

Reference a namespace-local `credentialsSecret` with a `github-client-secret`
entry. Briquettes replicas share browser sessions through PostgreSQL.
`briquettes.authentication.sessionLifetime` defaults to `8h` between GitHub
sign-ins. `briquettes.authentication.sessionIdleTimeout` defaults to `30m` without
authenticated workspace requests. Background workspace polling also renews the
idle timeout. The absolute lifetime bounds the access window for someone removed
from the GitHub team.

Set `briquettes.origin` to the private HTTPS origin reached by kagent and its
agents. It must be distinct from the browser origin. Use origins without paths
or trailing slashes in chart values. Helm validates the required authentication
settings when rendering the chart. Route the private origin to the
`<release>-machine` Service on the `machine` port. You can
enable `machineIngress` with a private ingress class or provide the private
route outside this chart. The `ingress` values configure the browser listener.

Set `briquettes.authentication.actorIssuer` to the Substrate actor issuer and
`callbackIssuer` to kagent's controller signing issuer. The first audience in
`briquettes.actorJwt.audiences` is the audience Briquettes verifies. The chart appends
`kagent-agent-info` to the Briquettes MCP registration for the pinned-session lookup.
Include it explicitly when supplying your own Briquettes MCP registration. In kagent, enable
`controller.push.signing.secretName`, configure `config.push.issuer`, and make
the controller's `/.well-known/jwks.json` and gRPC `ResolveAgentIdentity` method
reachable from Briquettes at that issuer over TLS with HTTP/2 support.
Mount any private trust roots using `briquettes.volumes` and `briquettes.volumeMounts`
and point `BRIQUETTES_ACTOR_CA_FILE` or `BRIQUETTES_CALLBACK_CA_FILE` to them using
`briquettes.env`. [Kagent callback signing](https://github.com/kagent-dev/kagent/blob/v1.0.1/docs/architecture/a2a-push-notifications.md#authentication-and-security)

## Agent resources and composition

[Commented values](values.yaml) expose the existing kagent resource specs in this
single chart. Each managed map entry creates one resource. Agents use their map
keys as names in the release namespace. The other managed resources use
`<release>-<key>` as their names.

| Values | Kubernetes resource |
| --- | --- |
| `models` | ModelConfig |
| `harnesses` | Harness |
| `mcpServers` | RemoteMCPServer |
| `egressPolicies` | EgressPolicy |
| `agentTemplates` | AgentTemplate |
| `agents` | Agent |

Entries have a native `spec` or an `existingRef`, plus the chart conveniences
explained below. Managed entries also accept `labels` and `annotations` for their
resource metadata; chart-owned labels take precedence. `agents` entries are the
Agent spec itself. References inside
specs use **map keys**, including `modelConfig.name`, `harnessRef.name`,
`template.ref.name`, MCP `server.name`, subagent `templateRef.name`, and Harness
summarizer/memory `modelConfigRef.name`. The chart resolves their release names.
Use an `existingRef` entry to supply a literal external name; do not put literal
external names directly into key references. Harness, AgentTemplate and
EgressPolicy references are namespace-local. Existing ModelConfig and
RemoteMCPServer references may include `namespace`; the external resource must
permit access from the release namespace.

See [`values.yaml`](values.yaml) for the bundled team roster and Agent
bindings. Each team references deployed Agents by name in the release namespace.
New work items use the configured team, and existing items retain their assigned
Agent names. Agents can share compatible Harnesses and AgentTemplates.
Compaction never selects a runtime, and no role selects a provider. Native
ModelConfig provider options and credentials are explicit:

```yaml
models:
  primary:
    spec:
      provider: OpenAI
      model: your-model
      apiKeySecret: model-credentials
      apiKeySecretKey: api-key
      openAI:
        baseUrl: https://api.openai.com/v1
        apiFormat: responses
harnesses:
  general:
    spec:
      kagent: {}
agentTemplates:
  platform:
    spec:
      modelConfig: {name: primary}
agents:
  platform:
    harnessRef: {name: general}
    template:
      ref: {name: platform}
```

Native runtime restrictions still apply. In particular, a Codex/OpenAI pairing
requires Responses API configuration and accepts only `baseUrl` and `apiFormat`
OpenAI options. The chart checks known managed pairings; kagent validates the
complete capability contract and existing resources during compilation. Provider
authentication, TLS, cross-namespace permissions, and other Kubernetes CEL rules
are validated by kagent admission. JSON Schema catches field/type mistakes but
does not execute CEL. This chart's schemas are pinned to the kagent revision
recorded in [testdata](../testdata/README.md).

### MCP registrations and tools

Add any remote MCP endpoint and select its tools from any AgentTemplate. This
creates a registration, not a Deployment for the server process. Deploy the
server separately. Protocol, headers, JWT authentication, timeout and TLS settings
use the native RemoteMCPServer spec.

Add tools to each template that needs them. Role defaults remain inherited:

```yaml
mcpServers:
  docs:
    spec:
      description: Library documentation
      url: https://docs.example/mcp
  tickets:
    spec:
      description: Ticket investigation
      url: https://tickets.example/mcp
agentTemplates:
  review:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: docs}
          tools: [resolve-library-id, query-docs]
      - mcp:
          server: {kind: RemoteMCPServer, name: tickets}
          tools: [get_issue, search_issues]
```

Review keeps its bundled bindings and receives the documentation and ticket tools.
Other templates keep their defaults without receiving these additions. Prompts,
skills, harness assignments and default compaction need no duplication in the
consumer. To give the same tools to several templates, list the additions under
each template. The [Flux example](../../examples/flux/briquettes.yaml)
demonstrates Context7 additions for each role alongside deployment-specific models
and endpoints.

Secret-backed MCP header values contain the **complete header value**, including
`Bearer ` when needed. Secrets remain outside values and runtime files. Actor-JWT
servers instead set `spec.actorJwt.audiences`. Kagent infers endpoint access and
native credential injection from the selected models/tools. Use supplemental
EgressPolicies for additional runtime access or special authentication, as in the
Ollama gateway example. Do not combine conflicting credentials on the same origin;
kagent checks the effective grants. A server can also be configured with native
server-side filter headers when that endpoint supports them; agent tool allowlists
are configured separately in `AgentTemplate.spec.tools`.

When changing a model or MCP endpoint, review any supplemental EgressPolicies
attached to it. Endpoint URLs and policy destinations are configured independently;
changing the URL does not rewrite a policy's `destinations[].origin` or credentials.
For example, changing `mcpServers.github.spec.url` may also require updating
`egressPolicies.github.spec.destinations` for the new endpoint.

MCP registrations use service names such as `kubernetes`, `grafana` and `github`;
any AgentTemplate can reference them. Their names do not assign them to a role.

The default `mcpServers.briquettes.briquettesEndpoint: true` derives the URL and actor JWT
from `briquettes.origin` and `briquettes.actorJwt`. To supply a normal endpoint on that
entry, set `briquettesEndpoint: false` and configure its native spec. Do not also set
`spec.url` or `spec.actorJwt` while `briquettesEndpoint` is enabled.

Tool composition follows this order:

1. The template's inherited `spec.tools` role defaults.
2. `agentTemplates.<key>.additionalTools` additions for that template.

Each addition uses a native kagent binding. Native subagent bindings are also
supported; their supplemental policy dependencies are included. Additions apply
only to the named template, including new managed template keys. A subagent's
own tools are configured on its template; it does not inherit its parent's
additions. Existing external AgentTemplates cannot be modified by this chart.

MCP bindings to the same resolved server (group/kind/namespace/name) are combined,
with explicit tool names deduplicated in first-seen order. All inputs are copied;
a local addition cannot change another template's permissions. Aliases keep all
of their supplemental policy dependencies even when they resolve to one server.
Conflicting binding options, such as different `requireApproval` values, fail
rendering. Mixing an explicit tool list with all-tools access also fails. Identical
subagent bindings are deduplicated by subagent name; conflicting definitions fail.
Combined bindings and allowlists must fit the pinned kagent limits.

`spec.tools` remains the deliberate full-replacement escape hatch: setting it
replaces that role's base list, then that template's additions still apply.
`spec.tools: []` clears just the base list. The addition lists themselves follow
normal Helm replacement rules across values files; they do not append between
values layers. `additionalTools: []` adds nothing and removes no inherited tools.

Omitting `mcp.tools` intentionally exposes all tools from that server. An explicit
empty `mcp.tools: []` list is rejected, since upstream treats it as all-tools
access. Default bindings preserve Briquettes's role permissions: foreman/platform
have sandbox reads; spec/implement/review also have writes and commands. Foreman
gets GitHub reads and PR updates; spec/implement also get PR creation;
review/platform have no GitHub binding. Overrides must retain the tools required
by their prompts and workflow. Tool registration does not change Briquettes's
server-side authorization.

### Prompts, skills, policies and existing resources

`agentTemplates.<key>.promptFile` selects a packaged `files/agents/<name>.md` prompt;
`spec.systemPrompt` or `spec.systemPromptFrom` takes precedence. `skillSet` selects
the packaged skills for a canonical role independently of the template key.
Additional native `spec.skills` entries are supported. A duplicate skill name is
rejected. `harnesses.<key>.compactionPromptFile` supplies a bundled summarizer prompt;
an explicit `spec.kagent.compaction.summarizer.promptTemplate` takes precedence.
The default foreman compacts before a model call once the prompt reaches
590,000 tokens and keeps the latest 32 events in full. This avoids a scheduled
summary after the foreman has answered. Its bundled prompt is `compaction`.
Custom summary prompts must contain `{conversation_history}`. Set both the
native compaction field and `compactionPromptFile` to `null` to disable
compaction while keeping the kagent Harness.

A Harness without `spec.substrate` uses `poolAssignments.agents` and
`snapshotLocation`. Supply native `spec.substrate` to choose a different worker
pool or snapshot location for that Harness; its native worker pool reference
contains the literal name and optional namespace.

Supplemental `egressPolicyRefs` on a model, MCP server, Harness or AgentTemplate
entry, or in an Agent spec, refer to `egressPolicies` keys. The chart collects and
deduplicates these across the selected dependency tree, including shared subagents,
compaction and memory models. An unselected resource contributes no grants.
The existing global `egressPolicyRefs.agents` / `.sandbox` lists are literal
external policy names. Supplemental policies can accompany existing references;
the chart cannot inspect external definitions for additional dependencies.

```yaml
mcpServers:
  shared:
    existingRef: {name: shared-tools, namespace: platform}
    egressPolicyRefs: [{name: extra-access}]
egressPolicies:
  extra-access:
    existingRef: {name: platform-access}
harnesses:
  shared:
    existingRef: {name: platform-runtime}
```

Set `spec: null` when replacing a default managed entry with `existingRef`, and
remove its chart-only prompt/skill/endpoint settings with `null` as applicable.
Define a new key to avoid merging with a default entry. Resource maps merge by
key; lists replace. Set default entries to `null` to remove them, and first remove
all references to those keys. Optional native fields can be removed with `null`;
the chart omits those fields from rendered specs.

### Git authentication

The chart targets kagent 1.1.0 and configures credential injection through
EgressPolicy destination `rules`. Git credentials are independent of GitHub MCP. Set
`git.githubCredentials.existingSecret` and `.key` to a complete Git Authorization
header: `Basic ` followed by base64 of `username:token`. The sandbox's
GitHub-scoped placeholder is replaced by the egress gateway for clone/fetch/push.
Removing GitHub MCP access does not remove Git authentication. Set
`git.githubCredentials: null` for anonymous Git; no GitHub placeholder header or
credential grant is then emitted. The default GitHub
MCP registration uses a separate `egressPolicies.github` Secret reference with a
`Bearer ` prefix, so that Secret key contains the raw token. The two keys may be
in the same externally provisioned Secret.

GitHub App installation tokens can be refreshed into these keys with External
Secrets Operator. Derive Git Basic auth from `x-access-token:<installation-token>`;
Briquettes does not need the App private key. Use repository contents permissions for
clone/push and the relevant PR permissions for MCP tools.

Select a digest-pinned `sandbox.image` with the required tools. The chart does
not select a language image or grant development download origins by default.
The [Flux example](../../examples/flux/briquettes.yaml) explicitly selects
a Go image and npm/Go/GitHub development origins. `sandbox.egressOrigins` replaces
that entire list; `[]` omits the policy and binding. Repository-origin policies
and `egressPolicyRefs.sandbox` remain additive. Development grants carry no
credentials and allow every path on each origin. The repository-origin policy
authenticates GitHub Git requests. See the [setup guide](../../README.md#run).

## Deployment configuration

`workerPools` maps pool keys to managed WorkerPools or existing WorkerPool
references. `poolAssignments.agents` selects the default pool for Harnesses
without an explicit `spec.substrate`; `poolAssignments.sandbox` selects the
SandboxTemplate pool. Both assignments must name a defined pool key and may
select the same key to share capacity. A managed pool belongs to the release
and uses the name `<release>-<key>-pool`, even when unassigned.

To use existing pools, set `existingRef` on the appropriate entries:

```yaml
workerPools:
  agents:
    existingRef:
      name: shared-agents
      namespace: worker-system
  sandboxes:
    existingRef:
      name: shared-sandboxes
      namespace: worker-system
```

The default assignments select these two entries. An `existingRef` uses the
literal WorkerPool name and optional namespace, and the release creates neither
a WorkerPool nor its ServiceAccount for that entry. Managed settings for an
external entry have no effect, including defaults inherited through Helm. Omit the namespace
for a pool in the release namespace. Cross-namespace references require kagent
1.1 or later with controller watch scope and RBAC that include the pool namespace.
To use a single external entry for both assignments, select its key in both
assignments and set any unused default pool entries to `null`.

Each managed pool exposes native `replicas`, `workerImage`, `sandboxClasses`, and
`template` settings from Substrate 1.1.0. The template supports `labels`,
`annotations`, `nodeSelector`, `tolerations`, `nodeAffinity`, `priorityClassName`,
`resources`, and `serviceAccountName`. It does not support full Pod affinity or
topology-spread constraints; node eligibility does not guarantee distribution.
The chart creates each managed pool's ServiceAccount by default. Set
`serviceAccount.create: false` and `template.serviceAccountName` to reference an
existing account. Otherwise a supplied name names the account the chart creates.
Use `serviceAccount.labels` and `serviceAccount.annotations` for identity metadata.
Keys in `ate.dev` and its subdomains are reserved by Substrate.

Worker `resources.requests` control Kubernetes scheduling reservations;
`resources.limits` set the shared worker budget Substrate uses to admit actors.
Individual agent/sandbox CPU and memory limits are configured separately in the
external kagent installation (`config.runtimeDefaults` and `config.sandboxes`).
Runtime defaults affect all its applicable agents, not just Briquettes.
Allow worker overhead when fitting actor limits into a worker's budget. gVisor
workspace files, temporary files, and processes share the actor memory limit.
Snapshot storage remains an external prerequisite selected by `snapshotLocation`.

Briquettes's workload controls live under `briquettes`: `image`, `replicas`,
`imagePullSecrets`, `resources`, `nodeSelector`, `tolerations`, `affinity`,
`topologySpreadConstraints`, `priorityClassName`, pod/deployment labels and
annotations, `serviceAccount`, `automountServiceAccountToken`, security contexts,
probes, strategy, termination grace period, `env`, `envFrom`, `volumes`, and
`volumeMounts`. Setting an individual probe to `null` omits it. To select
`strategy.type: Recreate`, also set `strategy.rollingUpdate: null` because Helm
merges maps. Supply a Briquettes service-account name to reference an existing
account; `create: true` creates that account instead. No application RBAC is
created. Connection environment variables, selectors, config checksum, and the
`config` volume/mount remain chart-owned; extra mounts cannot cover `/app/config`.
Explicit environment entries take precedence over `envFrom` sources in Kubernetes.

`service` supports type, port, labels, annotations, node port, cluster IP,
load-balancer class/source ranges, traffic policies, and session affinity.
`ingress` supports class, host, TLS, labels and annotations. Briquettes stays at the
root path and its Service selector and named HTTP target remain chart-owned.

This version replaces the role-specific agent values and provider connection
shorthand with the native resource maps above. Move `agents.<role>.model` and
prompts/tools into `agentTemplates.<role>`, compaction into a selected Harness,
and provider settings into native ModelConfigs. Move Platform endpoints into
`mcpServers`, MCP authentication into native specs or supplemental policies, and
Git credentials into `git.githubCredentials`. Old keys are rejected. Use the
updated [Flux example](../../examples/flux/briquettes.yaml) as a complete
reference. No compatibility values mode is provided.

Publish the chart before updating consumers. Use fresh conversations when changing
templates, tool permissions, models or runtime selection: existing sessions retain
prepared revisions. The default coding Harnesses are consolidated into one named
`<release>-codex` Harness, and Briquettes's MCP registration becomes `<release>-briquettes`. The infrastructure MCP
registrations use `<release>-kubernetes` and `<release>-grafana`.
Finish or stop existing work before retiring previous resources. Coordinate worker
pool changes during maintenance; see
[storage and recovery](../../docs/operations/storage-and-recovery.md#worker-pool-reconfiguration).

Charts publish to `oci://ghcr.io/ember-workbench/charts/briquettes` after the
matching image succeeds. Chart version, appVersion, and default image tag share
one release number. Leave `briquettes.image.tag` empty to keep them aligned.

Release charts also pin `skills.image` to the matching
`ghcr.io/example-org/project-22` image digest. Per-agent folders in
[`skills/agents`](../../skills/agents) select skills through relative symlinks;
packaging derives a compact index of names from those folders. See the
[skills guide](../../skills/README.md) to add or remove selections without editing
templates. Full skill contents are delivered only through the OCI image. Source charts
leave `skills.image` empty and omit skill bindings. Set it to a published
`repository@sha256:digest` before running the canonical agents, which depend on
these workflow skills.
To pull through an internal proxy without pinning an old release digest, set only
`skills.registry` to its hostname and optional port, for example:

```yaml
skills:
  registry: service-16.example.invalid:5000
```

The chart replaces the registry in `skills.image` and retains its repository path
and digest. Chart upgrades therefore keep selecting the matching skills version.
The proxy must serve that same path and digest. Leave `skills.registry` empty to
use the registry in `skills.image`; an empty `skills.image` still omits skills.

For direct anonymous pulls from GHCR, make the `briquettes-skills` package
public through its package settings after CI first publishes it.
This permits pulls without configuring Substrate registry credentials;
the Briquettes image, repository, and chart package retain their own visibility.
Substrate workers need registry access and credentials for private images;
`briquettes.imagePullSecrets` does not configure worker image pulls. New agent
sessions pick up changed skill bindings; existing sessions keep their revision.


The release image includes the React workspace at the Briquettes HTTP origin. The
chart’s root ingress also serves its assets and `/api` routes; no separate UI
service is needed. Its Briquettes configuration selects the release’s foreman for
conversation discovery and creation. Browser operations use Briquettes’s APIs;
provider sessions and A2A traffic stay server-side. Preserve SSE streaming through
your ingress (avoid response buffering or a timeout shorter than five minutes).

## Catalogue controller

The chart deploys the same Briquettes image as a separate `briquettes controller`
Deployment named `<release>-controller` with its own ServiceAccount. Set `briquettes.catalogueReplicas` to control
its scale independently of the API. The default is one. Zero pauses updates.
The namespace needs the kagent v1alpha3 Agent, Harness, AgentTemplate, ModelConfig and EgressPolicy resource types.
The controller Role grants namespace-wide ConfigMap list/watch. The informer
requests only ConfigMaps labelled `kagent.dev/prompt-library=true`. Briquettes
stores all their text keys, including unreferenced libraries, in PostgreSQL.
See [catalogue recovery](../../docs/operations/storage-and-recovery.md#agent-catalogue)
for permissions, leader election and startup behaviour.
