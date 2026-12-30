# Briquettes chart

This chart deploys Briquettes, the Agent catalogue controller, and the Briquettes MCP
registration. See [values.yaml](values.yaml) for settings and defaults.

## Installation

Provide these prerequisites before installation:

- kagent and Substrate installations compatible with [Chart.yaml](Chart.yaml).
- A dedicated PostgreSQL database and accessible snapshot storage.
- The Kubernetes namespace and referenced Secrets. kagent must watch that namespace.

Use the [Flux example](../../examples/flux/briquettes.yaml) to configure a release.

1. Select a published chart release.
2. Set `kagent.url` to the kagent gateway.
3. Configure [database access](#database) and [authentication](#authentication).
4. Set the [GitHub installation token](#github-installation-token).
5. Deploy the chart.
6. Configure [Agents](#agent-resources), WorkerPools, and [sandbox templates](#sandbox-template) before you start work.

Briquettes discovers repositories from the GitHub App installation. Create Agent teams in the Workspace.
Open Repositories to assign a team and a discovered sandbox template to each repository that needs new work.

## Workspace renderer

The chart runs the Veneer renderer in a separate Deployment with a private
Service. The Service selects renderer Pods for the configured Briquettes image
tag. The renderer image uses that tag with a `-veneer` suffix. Set a release
or commit tag when you override the chart default.

The chart creates a Secret with the shared renderer token and reuses it on
upgrade. Go serves the browser fallback when the renderer is unavailable.

## Database

Set `briquettes.databaseUrlSecret.name` to a Secret in the release namespace.
Set `briquettes.databaseUrlSecret.key` if the connection URI uses a key other than
`uri`. The API, controller, and migration containers use this Secret.

See [Installation and backup](../../docs/operations.md#installation-and-backup)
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
`kagent-agent-info` to the Briquettes MCP registration for identity lookup.

In kagent, enable callback signing with `controller.push.signing.secretName`.
Configure `config.push.issuer`. Make the issuer's `/.well-known/jwks.json` and gRPC
`ResolveAgentIdentity` method accessible to Briquettes over TLS with HTTP/2 support.
If the callback destination uses a private address, configure
`config.push.allowPrivateNetworks` in kagent.

To use a private certificate authority, mount its trust bundle with
`briquettes.volumes` and `briquettes.volumeMounts`. Set `BRIQUETTES_ACTOR_CA_FILE` or
`BRIQUETTES_CALLBACK_CA_FILE` through `briquettes.env`.

## Agent resources

Deploy native Agents, AgentTemplates, Harnesses, and their dependencies in the
release namespace. Configure models, skills, prompts, and external MCP servers
in those resources. The catalogue discovers Agents in the namespace.

The chart creates one `RemoteMCPServer` named `briquettes`. Its URL and actor JWT
settings come from [Briquettes authentication](#authentication). Add a tool binding
in an AgentTemplate to give an Agent access to Briquettes tools.

```yaml
spec:
  tools:
    - mcp:
        server: {kind: RemoteMCPServer, name: briquettes}
```

This binding makes all Briquettes tools available to the Agent. Select specific
tool names with `mcp.tools` to limit its capabilities. See the
[tool definitions](../../internal/mcpserver/) and
[work item contract](../../docs/workflow-contract.md#briquettes-tools).

## Sandbox template

Create native SandboxTemplate resources in the release namespace. Configure their WorkerPools, snapshot
storage, and network grants in kagent.

Use a digest-pinned sandbox image with Git, Bash, `ls`, `grep`, and the tools
that repositories need. Configure network access for repository Git operations
and dependency downloads. Git operations require the appropriate credentials
in the egress gateway.

## GitHub installation token

Set `briquettes.githubInstallationTokenSecret.name` and
`briquettes.githubInstallationTokenSecret.key` to the Secret with the raw GitHub
App installation token. Briquettes mounts this Secret as a read-only volume and
reads the token for repository discovery and lookup.

Configure the credentials for sandbox Git and GitHub MCP in their own native
resources. An external credential issuer can refresh the Secret keys. Use the
GitHub App permissions that the selected repository operations require.

## Deployment configuration

Set Briquettes's workload and container settings under `briquettes`. A null startup,
readiness, or liveness probe omits that probe. To set `strategy.type: Recreate`,
also set `strategy.rollingUpdate: null`. Briquettes's connection environment variables,
and selectors belong to the chart.

Use `ingress` for the browser HTTPS origin and `machineIngress` for the internal
HTTPS origin. The release image serves the Ember workspace and API from its
browser listener. Use ingress settings that permit SSE streaming without response
buffering. See [Browser task subscriptions](../../docs/events.md#browser-task-subscriptions).

Release charts use the matching Briquettes image tag. Leave `briquettes.image.tag` empty
to select the chart's appVersion. `briquettes.imagePullSecrets` applies to Briquettes Pods.
Configure worker image access through Substrate.

For changes to worker pools and Agent resources, see
[storage and recovery](../../docs/operations.md#worker-pool-reconfiguration).

## Catalogue controller

The chart creates a separate `briquettes controller` Deployment with its own
ServiceAccount. Set `briquettes.catalogueReplicas` to control its scale independently
of the API. Set it to zero to pause catalogue updates. See
[Agent catalogue recovery](../../docs/operations.md#agent-catalogue)
for permissions, leader election, and troubleshooting.
