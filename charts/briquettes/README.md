# Briquettes chart

This chart deploys Briquettes, the Agent catalogue controller, agent resources,
worker pools, and a sandbox template. See [values.yaml](values.yaml) for the
available settings and defaults.

## Installation

Provide these prerequisites before installation:

- kagent and Substrate installations compatible with [Chart.yaml](Chart.yaml).
- A dedicated PostgreSQL database and snapshot storage accessible to Substrate.
- The Kubernetes namespace and referenced Secrets. kagent must watch that
  namespace. Substrate must have access to the worker resources and storage.

Use the [Flux example](../../examples/flux/briquettes.yaml) to configure a
release.

1. Select a published chart release.
2. Set `kagent.url` to the kagent gateway.
3. Configure [database access](#database) and [authentication](#authentication).
4. Set the model, MCP, and GitHub installation token settings.
5. Select the worker pools and sandbox image. See [Deployment configuration](#deployment-configuration).

Briquettes discovers repositories from the GitHub App installation. Create teams
and assign repositories in the Workspace. The chart supplies the default
sandbox template in the release namespace.

## Database

Set `briquettes.databaseUrlSecret.name` to a Secret in the release namespace.
Set `briquettes.databaseUrlSecret.key` if the connection URI uses a key other than
`uri`. The API, controller, and migration containers use this Secret.

See [Installation and backup](../../docs/operations/storage-and-recovery.md#installation-and-backup)
for database permissions, connection requirements, and migration behavior.

## Authentication

Configure the GitHub App for browser sign-in.

1. Set `briquettes.authentication.browserOrigin` to the browser HTTPS origin.
2. Set `githubOrganization`, `githubTeam`, and `githubClientID` under
   `briquettes.authentication`.
3. Register `/api/auth/github/callback` at the browser origin in the GitHub App.
4. Give the App read-only **Members** organization permission.
5. Set `briquettes.authentication.credentialsSecret` to a namespace-local Secret
   with a `github-client-secret` entry.

Set `briquettes.authentication.sessionLifetime` and `sessionIdleTimeout` to control
session expiry. See the [browser authentication contract](../../docs/workflow-contract.md#browser-authentication).

Configure the machine listener.

1. Set `briquettes.origin` to a separate HTTPS origin accessible to kagent and its
   agents.
2. Route that origin to the `<release>-machine` Service on the `machine` port.
   Use `machineIngress` or provide the route separately.
3. Set `briquettes.authentication.actorIssuer` to the Substrate actor issuer.
4. Set `briquettes.authentication.callbackIssuer` to the kagent controller issuer.
5. Set `briquettes.actorJwt.audiences` to the requested audiences. Briquettes verifies
   the first audience.

Use origins without paths or trailing slashes. The chart appends
`kagent-agent-info` to the Briquettes MCP registration for identity lookup. Include
that audience if you supply your own registration.

In kagent, enable callback signing with `controller.push.signing.secretName`.
Configure `config.push.issuer`. Make the issuer's `/.well-known/jwks.json` and gRPC
`ResolveAgentIdentity` method accessible to Briquettes over TLS with HTTP/2 support.
If the callback destination uses a private address, configure
`config.push.allowPrivateNetworks` in kagent.

To use a private certificate authority, mount its trust bundle with
`briquettes.volumes` and `briquettes.volumeMounts`. Set `BRIQUETTES_ACTOR_CA_FILE` or
`BRIQUETTES_CALLBACK_CA_FILE` through `briquettes.env`.

## Agent resources and composition

Each map entry creates one managed resource or references an existing resource.
Managed Agents use the map key as their name. Other managed resources use
`<release>-<key>`. All reside in the release namespace.

| Values | Kubernetes resource |
| --- | --- |
| `models` | ModelConfig |
| `harnesses` | Harness |
| `mcpServers` | RemoteMCPServer |
| `egressPolicies` | EgressPolicy |
| `agentTemplates` | AgentTemplate |
| `agents` | Agent |

Use the native `spec` for managed resources. Set `existingRef` to reference a
resource that another deployment manages. The `agents` entries contain the
Agent spec directly. Managed resource entries also support `labels` and
`annotations`. Chart-owned labels have precedence.

Use map keys for resource references in specs. For example, use the matching
key for `modelConfig.name`, `harnessRef.name`, `template.ref.name`, and MCP
`server.name`. The chart converts keys to resource names. For `existingRef`,
use the literal resource name. Existing ModelConfig and RemoteMCPServer
references can specify a namespace. Harness, AgentTemplate and EgressPolicy
references remain namespace-local.

The following example pairs an Agent with a model, Harness, and template.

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

Agents can share Harnesses and templates. Native runtime restrictions apply.
For a Codex/OpenAI pairing, use the Responses API. Only `baseUrl` and `apiFormat`
OpenAI options are permitted. The chart checks managed pairings.
kagent validates admission and compatibility for all referenced resources.
See the [pinned schema information](../testdata/README.md).

### MCP registrations and tools

A RemoteMCPServer registration identifies an existing MCP server. Deploy the
server separately. Use its native `spec` for protocol, TLS, header, timeout, and
JWT settings. Add bindings to the AgentTemplate that needs the tools.

```yaml
mcpServers:
  docs:
    spec:
      description: Library documentation
      url: https://docs.example.com/mcp
agentTemplates:
  review:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: docs}
          tools: [resolve-library-id, query-docs]
```

The chart combines an AgentTemplate's `spec.tools` and its `additionalTools`.
Set `spec.tools` to replace its base list. Set `spec.tools: []` to clear that base
list. Additions still apply. Helm replaces `additionalTools` lists across values
files. An empty additions list leaves the base list in place.

If you omit `mcp.tools`, the agent can access all tools from that server. An
explicit empty list is invalid. The chart combines explicit tool lists for the
same resolved server and removes duplicates. Conflicts in binding options or
between all-tools and explicit selections cause rendering to fail. Native
subagent bindings use their own template's tool configuration. Conflicting
subagent definitions also cause rendering to fail.

See [values.yaml](values.yaml) for default role bindings. Preserve the bindings
that the selected agent requires. Briquettes separately checks caller authorization.

The default `mcpServers.briquettes.briquettesEndpoint` derives its URL and actor JWT from
`briquettes.origin` and `briquettes.actorJwt`. To override the URL or JWT, set
`briquettesEndpoint: false` and configure the native `spec`.

Secret-backed MCP headers contain the full header value, including the required
prefix. Put credential values in Secrets. Actor JWT servers use
`spec.actorJwt.audiences`. When a model or MCP endpoint changes, check the
supplemental EgressPolicies. Endpoint settings and policy destinations are
independent. kagent checks the effective network grants.

### Prompts, skills, policies and existing resources

`agentTemplates.<key>.promptFile` selects a packaged prompt. Native
`spec.systemPrompt` or `spec.systemPromptFrom` takes precedence.
`skillSet` selects the packaged skills by role independently of the template key.
Native `spec.skills` can add skills. The chart rejects duplicate skill names.

`harnesses.<key>.compactionPromptFile` selects a packaged summarizer prompt.
An explicit `spec.kagent.compaction.summarizer.promptTemplate` takes precedence.
Custom summary prompts must contain `{conversation_history}`. To disable
compaction, set both `spec.kagent.compaction` and `compactionPromptFile` to `null`.

Set `egressPolicyRefs` on models, MCP servers, Harnesses, AgentTemplates, or Agents
to include supplemental policies by map key. The chart collects these policies
from selected dependencies, including subagents and compaction and memory models.
It cannot inspect the dependencies of an existing resource. Supply supplemental
references for those resources where necessary. The global
`egressPolicyRefs.agents` and `egressPolicyRefs.sandbox` lists use literal policy
names.

```yaml
mcpServers:
  shared:
    existingRef: {name: shared-tools, namespace: example}
    egressPolicyRefs: [{name: extra-access}]
egressPolicies:
  extra-access:
    existingRef: {name: example-access}
```

When you replace a managed entry with `existingRef`, set `spec: null`. Remove
chart-only prompt, skill, or endpoint settings that no longer apply. Use a new
map key to avoid merging with an existing default. Remove references before you
set a default resource entry to `null`.

### Git authentication

To authenticate sandbox Git operations to GitHub, set
`git.githubCredentials.existingSecret` and `git.githubCredentials.key`.
The referenced key contains the full Git Authorization header. For example,
use `Basic ` followed by the base64 encoding of `x-access-token:<installation-token>`.
The egress gateway replaces the placeholder header on Git requests.
Set `git.githubCredentials: null` to use anonymous Git.

GitHub MCP uses its own `egressPolicies.github` Secret reference. That Secret
key contains the raw token because the policy supplies the `Bearer ` prefix.
Set `briquettes.githubInstallationTokenSecret.name` and
`briquettes.githubInstallationTokenSecret.key` to the Secret with the raw token.
Briquettes mounts this Secret as a read-only volume and reads the token for each
request. An external credential issuer can refresh the Secret keys.
Use the GitHub App permissions that the selected repository operations require.

Set `sandbox.image` to an image with Git, Bash, `ls`, `grep`, and the development
tools that repositories need. Pin the image by digest. Set `sandbox.egressOrigins`
to the HTTP(S) origins that the sandbox needs for development downloads. Origin
grants permit all paths. Helm replaces the full list when it applies an override.
An empty list removes the development grants. Repository-origin grants and
`egressPolicyRefs.sandbox` continue to apply.

## Deployment configuration

`workerPools` defines managed WorkerPools or references existing pools.
`poolAssignments.agents` selects the default pool for Harnesses without an
explicit `spec.substrate`. `poolAssignments.sandbox` selects the sandbox pool.
Both assignments use defined map keys. They can select the same pool.
Each managed pool uses the name `<release>-<key>-pool`.

To use an existing pool, set `existingRef` with its literal name and optional
namespace. The chart creates no WorkerPool or ServiceAccount for that entry.
The existing pool must permit access from the release namespace.

```yaml
workerPools:
  agents:
    existingRef:
      name: shared-agents
      namespace: example
  sandboxes:
    existingRef:
      name: shared-sandboxes
      namespace: example
```

Managed pools accept `replicas`, `workerImage`, `sandboxClasses`, and the native
WorkerPool `template` settings. Use `template.nodeAffinity` for node eligibility.
Worker pools do not support full Pod affinity or topology-spread constraints.
Set `serviceAccount.create: false` and `template.serviceAccountName` to use an
existing ServiceAccount. Otherwise the chart creates an account. See
[values.yaml](values.yaml) for the worker and API workload settings.

Worker `resources.requests` control Kubernetes scheduling. Worker limits control
the shared capacity for actors. Configure individual agent and sandbox resource
limits in kagent. Include worker overhead in the capacity budget. With gVisor,
workspace files and temporary files use the same actor memory limit as processes.
Set `snapshotLocation` to existing snapshot storage that Substrate can access.

Set Briquettes's own workload and container settings under `briquettes`. A null startup,
readiness, or liveness probe omits that probe. To set `strategy.type: Recreate`,
also set `strategy.rollingUpdate: null`. Briquettes's connection environment variables,
selectors, and config mount belong to the chart. Do not mount over `/app/config`.

Use `ingress` for the browser HTTPS origin and `machineIngress` for the internal
HTTPS origin. The release image serves the Ember workspace and API from its
browser listener. Use ingress settings that permit SSE streaming without response
buffering. See [Browser task subscriptions](../../docs/events.md#browser-task-subscriptions).

For changes to worker pools and agent resources, follow
[storage and recovery](../../docs/operations/storage-and-recovery.md#worker-pool-reconfiguration).

## Images and skills

Release charts use the matching Briquettes image tag. Leave `briquettes.image.tag`
empty to select the chart's appVersion. Releases also pin `skills.image` to the
matching skill image digest. Source charts can use a digest-pinned skills image.
An empty `skills.image` omits packaged skill bindings. The bundled agents need
their workflow skills. See the [skills guide](../../skills/README.md) for packaging.

Set `skills.registry` to the host and optional port of a registry proxy to
replace only the registry in `skills.image`. The proxy must serve the same
repository path and digest. Configure worker access to private images through
Substrate. `briquettes.imagePullSecrets` applies to Briquettes Pods.

## Catalogue controller

The chart creates a separate `briquettes controller` Deployment with its own
ServiceAccount. Set `briquettes.catalogueReplicas` to control its scale independently
of the API. Set it to zero to pause catalogue updates. See
[Agent catalogue recovery](../../docs/operations/storage-and-recovery.md#agent-catalogue)
for permissions, leader election, and troubleshooting.
