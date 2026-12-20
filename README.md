# Briquettes

Briquettes is an Agentic Software Factory. Create a repository work item in
Briquettes’s web workspace. Its assigned foreman messages the available experts,
retrieves their responses, and explicitly completes the item when the goal is met.

One process hosts the Ember workspace, native MCP at `/mcp`, standard A2A tasks, workspace/work-item REST APIs, and River workers.
PostgreSQL stores work items, conversation bindings and queued jobs. kagent
retains execution state, answers, and transcripts.

## Requirements

- The Go version pinned in [go.mod](go.mod).
- Helm 4 and Bash for the chart tests included in `go test ./...`.
- Node.js 24.23.0 and npm for frontend development/builds (not required in the release image).
- A dedicated PostgreSQL database accessible to all replicas. Use PostgreSQL 17 to match CI.
- A kagent gateway compatible with the pinned client.
- Dedicated agents with the identities and tool allowlists described below.

[The Helm chart](charts/briquettes/README.md) packages Briquettes, its agent team,
MCP bindings, separate agent/sandbox worker pools, and a sandbox template for Flux. Supply repositories,
provider connections, model selections, and credential references through values.
[Canonical identities](charts/briquettes/files/agents/) are packaged with the matching release.
Prepared conversations retain their identities; start fresh conversations when
deploying changed tool contracts.

## Run

The shared sandbox supplies Bash, `ls`, and `grep`. Briquettes delegates through
kagent's existing file/process APIs; it installs no executable into the sandbox.
Briquettes and the sandbox do not need matching CPU architectures.

Edit [config/briquettes.yaml](config/briquettes.yaml) for repository and expert
bindings. Agents and sandbox templates are provisioned separately. A repository may select
a sandbox template by name, for example `sandbox: markdown`. Briquettes
freezes this selection at work-item creation and clones the repository into a
sandbox only when the foreman requests one. Configure a Git remote reachable
through the template's egress policy.

For direct GitHub HTTPS remotes, the chart authenticates sandbox Git through
egress using a Basic Authorization value derived from the PR token. Provision
the additional Secret key described in the [chart setup](charts/briquettes/README.md)
before switching private repositories. The token stays outside the sandbox.

Select a digest-pinned `sandbox.image` containing the tools your repositories
need, and configure `sandbox.egressOrigins` for development downloads. The chart
has no default development image or additional download grants. The
[Flux example](examples/flux/briquettes.yaml) explicitly selects a Go image
and public npm/Go/GitHub download origins. Helm list overrides replace the full
list; include every origin you want to retain. `[]` omits the development policy.
Repository-origin grants and `egressPolicyRefs.sandbox` remain additive. Origins
allow all paths, including all buckets at `service-18.example.invalid`.
Go's default proxy, direct-fetch fallback, and checksum verification stay enabled;
direct fetches still require allowed origins. Browser downloads, OS package
mirrors, and private-registry credentials require separate configuration. Egress
permissions do not install tools in the sandbox image; Ember work needs an image
with Node.js and npm.

```sh
cp .env.example .env
# Edit endpoints, then export the settings:
set -a
. ./.env
set +a
go run ./cmd/api migrate
go run ./cmd/api
```

| Setting | Purpose | Default |
| --- | --- | --- |
| `KAGENT_URL` | kagent gateway endpoint | Required |
| `BRIQUETTES_WEBHOOK_BASE_URL` | Internal HTTPS origin for MCP and response callbacks | Required |
| `BRIQUETTES_BROWSER_ORIGIN` | Browser-facing HTTPS origin | Required |
| `BRIQUETTES_GITHUB_ORGANIZATION`, `BRIQUETTES_GITHUB_TEAM` | GitHub organization and direct-membership team slug | Required |
| `BRIQUETTES_GITHUB_CLIENT_ID`, `BRIQUETTES_GITHUB_CLIENT_SECRET` | Organization-owned GitHub App login credentials | Required |
| `BRIQUETTES_SESSION_LIFETIME` | Maximum time between GitHub sign-ins | `8h` |
| `BRIQUETTES_SESSION_IDLE_TIMEOUT` | Browser session timeout without authenticated workspace requests | `30m` |
| `BRIQUETTES_ACTOR_ISSUER`, `BRIQUETTES_CALLBACK_ISSUER` | Trusted HTTPS issuers for Substrate actor and kagent callback JWTs | Required |
| `BRIQUETTES_ACTOR_AUDIENCE` | Audience requested for Briquettes MCP tokens | `briquettes` |
| `BRIQUETTES_ACTOR_CA_FILE`, `BRIQUETTES_CALLBACK_CA_FILE` | PEM trust bundles for private issuer certificates | System trust roots |
| `BRIQUETTES_DATABASE_URL` | PostgreSQL connection URI for the Briquettes database | Required |
| `BRIQUETTES_CONFIG` | Repository and expert bindings | `config/briquettes.yaml` |
| `BRIQUETTES_LISTEN_ADDRESS`, `BRIQUETTES_MACHINE_LISTEN_ADDRESS` | Browser and machine HTTP listeners behind TLS | `:8000`, `:8001` |

Register `<browser origin>/api/auth/github/callback` on the App and approve
read-only **Members** organization permission on the installation. Provision
the App's OAuth client secret for Briquettes. External Secrets Operator
can continue minting installation tokens for repository Git and GitHub
MCP through the [chart's egress Secret references](charts/briquettes/README.md#git-authentication).
Configure kagent callback signing and the internal route as described in the
[chart guide](charts/briquettes/README.md#authentication).

The Helm chart runs `briquettes migrate` automatically in an init container.
It also deploys a separate [catalogue controller](docs/operations/storage-and-recovery.md#agent-catalogue)
to watch Agents, Harnesses, AgentTemplates, ModelConfigs, EgressPolicies and
labelled prompt libraries. Its Role permits namespace-wide ConfigMap list/watch.
Starting the API locally leaves that controller off. To create Work items,
use a database populated by the controller for the same namespace. Every
configured team member must be present in the Agent catalogue.
Set `briquettes.databaseUrlSecret.name` to the PostgreSQL Secret name. The key
`briquettes.databaseUrlSecret.key` defaults to `uri` for CloudNativePG.
For standalone execution, run the migration command before starting the server.
Both Briquettes and River migrations require schema privileges. Use a direct or session-pooled
connection. For local development, `docker compose up --build` starts PostgreSQL,
runs the migration command, then starts Briquettes. Configure a reachable kagent
gateway and HTTPS routes to both Briquettes listeners. When the callback origin
resolves to a private address, configure kagent's `config.push.allowPrivateNetworks`
for that deployment.

## Web workspace

Build the frontend, start Briquettes as above, then open `BRIQUETTES_BROWSER_ORIGIN` and
sign in with GitHub:

```sh
npm --prefix web ci
npm --prefix web run build
```

For authenticated development, rebuild the frontend with `npm --prefix web run
build` and use the Go-served workspace behind `BRIQUETTES_BROWSER_ORIGIN`. This
keeps the GitHub callback, workspace shell, and APIs on the same HTTPS origin.
Release images build and serve the frontend themselves. Fonts are bundled locally.
The original moon favicon, app icons, Apple touch icons, and standalone web app
manifest are bundled from `web/public`. On iPhone or iPad, use Safari’s Share →
Add to Home Screen to install the workspace with its moon icon.
Configure named teams and assign a team to every repository in
[`config/briquettes.yaml`](config/briquettes.yaml). The Helm chart provides the
`repository-delivery` team. Agent and sandbox template names resolve in the
deployment namespace.

The workspace opens on Work items and shows recent work items in the sidebar.
Select **New work item**, choose the repository, and enter a title and
description. Briquettes assigns the repository’s team, opens its Foreman
conversation, and the browser sends the description as the first message.
Expert conversations appear as the Foreman delegates. Work items link to their
conversations, swim lanes, and cancellation. Expert transcripts are read-only.

The UI supports narrow screens, keyboard navigation, focus-managed dialogs,
reduced motion, and safe Markdown/code rendering. Browser drafts remain on the
same device. A dropped connection preserves drafts and recovers history before
re-subscribing; it never automatically repeats an uncertain send.

The [OpenAPI contract](api/openapi.yaml) is independent of Ember. Briquettes exposes
A2A 1.0 JSON-RPC at `/api/a2a`, advertised by `/.well-known/agent-card.json`.
Signed-in browser clients can send messages, read, list, and subscribe to tasks,
and request cancellation. A first send needs no separate session-creation call. Optional
workspace APIs supply named conversation discovery, bounded transcripts and
work-item relationships. See [the task contract](docs/workflow-contract.md#browser-task-api).

## Agent contract

All Briquettes MCP tools use the `br_` prefix.

| Tool | Foreman | Spec, Implement, Review | Platform |
| --- | --- | --- | --- |
| `br_find_work_items` | Yes | | |
| `br_get_work_item` | Yes | | |
| `br_list_experts` | Yes | | |
| `br_send_expert_message` / `br_get_expert_response` | Yes | | |
| `br_complete_work_item` | Yes | | |
| `br_request_sandbox` | Yes | | |
| `br_get_sandbox` | Yes | Yes | Yes |
| `br_sandbox_read_file` | Yes | Yes | Yes |
| `br_sandbox_list_files` / `br_sandbox_grep_file` | Yes | Yes | Yes |
| `br_sandbox_write_file` / `br_sandbox_edit_file` | | Yes | |
| `br_sandbox_bash` | | Yes | |
| `br_sandbox_read_command` / `br_sandbox_cancel_command` | | Yes | |

Shell calls wait briefly, then return a handle for commands still running.
Experts retain that handle to read progress or cancel the command. See the
[sandbox command contract](docs/workflow-contract.md#sandbox-preparation-and-tools) for execution,
output and cleanup semantics.

In [briquettes.yaml](config/briquettes.yaml), set `foreman` to the coordinating
agent’s deployed name. Key each entry in `experts` by the deployed agent name
and give it a description for delegation. A team can have just a foreman.
Briquettes saves the selection at work-item creation.

```yaml
teams:
  delivery:
    name: Delivery
    foreman: lead
    experts:
      release-engineer:
        description: Check release readiness and report blockers.
```

Platform investigates infrastructure and related code through read-only
Kubernetes, Helm, Prometheus, and Grafana tools. The foreman supplies context in
its message and can dispatch Platform before sandbox preparation. Once the
sandbox is prepared, Platform has the same status, read, list, and search tools
as the foreman.

`br_get_work_item()` reads the current conversation's item without an ID.
`br_complete_work_item(summary)` completes that same item and returns its full state.
Briquettes checks the authenticated Foreman conversation against the recorded
assignment. `br_find_work_items()` still lists all retained items, and REST
reads still accept an item ID.

Each work item records its assigned Foreman conversation. The Foreman supplies
the repository context an expert needs in each assignment.

The [Helm chart](charts/briquettes/README.md#agent-resources-and-composition)
exposes native kagent resource specs. Configure models and MCP servers once, select
tool bindings in AgentTemplates, and pair each Agent with an explicit Harness.
Agent roles do not determine the runtime or model provider.

See the tool contracts for [expert messaging](docs/workflow-contract.md#messaging-and-responses)
and [sandbox preparation](docs/workflow-contract.md#sandbox-preparation-and-tools).

The shared sandbox's local-style `br_sandbox_*` tools are available after
preparation. Briquettes resolves the sandbox from the owning foreman or a recorded
expert conversation; no sandbox IDs are passed in tool calls. The six
`br_sandbox_*` tools return readable text; bash waits for completion (60 seconds
by default, up to 600), captures up to 64 KiB and stops the command process group on timeout
or cancellation. No process handles or base64 are exposed. Deploy matching agent
tool allowlists and use fresh conversations/sandboxes for this replacement. The
foreman directs the work, including Markdown/specification authoring, review,
and pushing a branch. There is no mandatory stage order or writer lock, and
this increment does not create PRs or merge changes. Session-specific
integrations and credentials remain separate from sandbox capabilities.

kagent binds tools to agent sessions. Briquettes authenticates agent calls using
Substrate actor JWTs and checks the session against the work item's frozen team.
Workspace APIs require a valid browser session.

## Read work items

Use the signed-in workspace's work item list and deep links. The browser uses
`GET /api/work-items` and `GET /api/work-items/{id}` with the Briquettes session cookie.

The collection returns all retained items without public filters or pagination.
Every replica can read the new item and its conversation after creation returns.
Detail includes ticket/repository fields, owning foreman, expert sessions with
their task references, and the completion summary. It does not copy transcripts
or expert statuses from kagent. `POST /api/work-items` creates a work item with its
assigned Foreman conversation. `GET /healthz` checks the HTTP listener.

## Build and development

```sh
scripts/ci-go.sh
go build -o bin/briquettes ./cmd/api
```

Default checks run vet, tests, and race checks without Docker, live models, or
external services. Run the PostgreSQL integration suite with Testcontainers as described in
[development](docs/development.md).

See [architecture](docs/how-it-works.md),
[contracts](docs/workflow-contract.md), [events](docs/events.md),
[storage/recovery](docs/operations/storage-and-recovery.md), and
[OpenAPI](api/openapi.yaml). [CI](.github/workflows/ci.yml) and
[Dockerfile](Dockerfile) own release/build configuration.

[Agent skills](skills/README.md) are bundled separately with
[Dockerfile.skills](Dockerfile.skills). Release charts pin that image by digest
and attach workflow skills to each agent, plus ponytail to implement. Source charts
require a published `skills.image` digest to run the canonical agents' workflows. To build the
bundle locally:

```sh
docker build -f Dockerfile.skills -t briquettes-skills:dev .
```
