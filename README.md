# Briquettes

Briquettes is an Agentic Software Factory. Start a conversation with its
foreman in Briquettes’s web workspace (or in kagent). The foreman creates a work item, messages the available
experts, retrieves their responses, and explicitly completes the item when the
goal is met.

One process hosts the Ember workspace, native MCP at `/mcp`, standard A2A tasks, workspace/work-item REST APIs, and a
Temporal worker. Temporal retains work-item state and conversation/task
references; kagent retains execution state, answers, and transcripts.

## Requirements

- The Go version pinned in [go.mod](go.mod).
- Node.js 24.23.0 and npm for frontend development/builds (not required in the release image).
- A Temporal service with the configured namespace.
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
a sandbox template with `sandbox.namespace` and `sandbox.template`; Briquettes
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
go run ./cmd/api
```

| Setting | Purpose | Default |
| --- | --- | --- |
| `KAGENT_URL` | kagent gateway endpoint | Required |
| `BRIQUETTES_WEBHOOK_BASE_URL` | Briquettes origin reachable from kagent | Required |
| `TEMPORAL_ADDRESS` | Temporal frontend | `localhost:7233` |
| `TEMPORAL_NAMESPACE` | Work-item workflow namespace | `briquettes` |
| `BRIQUETTES_CONFIG` | Repository and expert bindings | `config/briquettes.yaml` |
| `BRIQUETTES_LISTEN_ADDRESS` | HTTP listener | `:8000` |

Briquettes does not need a GitHub App private key. Supply Git/MCP credentials through
the egress Secret references described in the [chart guide](charts/briquettes/README.md).
An external issuer such as External Secrets Operator can mint and refresh App
installation tokens without exposing the private key to Briquettes or its sandboxes.

With an installed Temporal CLI, use `temporal server start-dev --namespace
briquettes`. Alternatively, `docker compose up --build` runs the
application and persistent development Temporal. Configure a reachable kagent
gateway and a Briquettes origin that kagent can reach. Use HTTPS for the webhook
origin. For development, set kagent's `config.push.allowHttp` for HTTP or
`config.push.allowPrivateNetworks` for private addresses.

## Web workspace

Build the frontend, start Briquettes as above, then open `http://localhost:8000`:

```sh
npm --prefix web ci
npm --prefix web run build
```

For frontend development, keep Briquettes running and use Vite’s development server:

```sh
npm --prefix web run dev
# Optional, when Briquettes uses another origin:
BRIQUETTES_API_ORIGIN=http://127.0.0.1:9000 npm --prefix web run dev
```

The development server proxies `/api` to Briquettes (port 8000 by default). Release
images build and serve the frontend themselves. Fonts are bundled locally.
The original moon favicon, app icons, Apple touch icons, and standalone web app
manifest are bundled from `web/public`. On iPhone or iPad, use Safari’s Share →
Add to Home Screen to install the workspace with its moon icon.
Configure `foreman.namespace` and `foreman.name` in `config/briquettes.yaml`; the Helm
chart binds these to its foreman automatically.

Select New conversation to open the workspace and describe your goal. The first
send creates a foreman conversation with a short title derived from your request;
there is no naming dialog. Enter sends your request; Shift+Enter inserts a newline.
Inspect the connected spec, implementation, review, and platform conversations as the foreman
delegates. Work items link to role swim lanes and cancellation. Expert transcripts are read-only;
direct the team through the foreman. No work item is created merely by opening a
conversation. Work states, transcripts, tool activity, and request states come
from Briquettes/provider records; the UI contains no sample work.

The UI supports narrow screens, keyboard navigation, focus-managed dialogs,
reduced motion, and safe Markdown/code rendering. Browser drafts remain on the
same device. A dropped connection preserves drafts and recovers history before
re-subscribing; it never automatically repeats an uncertain send.

The [OpenAPI contract](api/openapi.yaml) is independent of Ember. Briquettes exposes
A2A 1.0 JSON-RPC at `/api/a2a`, advertised by `/.well-known/agent-card.json`.
Other clients can send messages, read/list/subscribe to tasks and request task
cancellation. A first send needs no separate session-creation call. Optional
workspace APIs supply named conversation discovery, bounded transcripts and
work-item relationships. See [the task contract](docs/workflow-contract.md#operator-task-api).

Authentication enforcement remains deferred for these APIs, as for the existing
REST surface. Deploy behind your existing trusted access boundary.

## Agent contract

All Briquettes MCP tools use the `br_` prefix.

| Tool | Foreman | Spec, Implement, Review | Platform |
| --- | --- | --- | --- |
| `br_create_work_item` | Yes | | |
| `br_find_work_items` | Yes | | |
| `br_get_work_item` | Yes | | |
| `br_send_spec_message` / `br_get_spec_response` | Yes | | |
| `br_send_implement_message` / `br_get_implement_response` | Yes | | |
| `br_send_review_message` / `br_get_review_response` | Yes | | |
| `br_send_platform_message` / `br_get_platform_response` | Yes | | |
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

Configure `spec`, `implement`, `review`, and `platform` under `experts` in
[briquettes.yaml](config/briquettes.yaml). Each specifies its namespace and agent name.
Briquettes freezes these bindings when creating an item.

Platform investigates infrastructure and related code through read-only
Kubernetes, Helm, Prometheus, and Grafana tools. The foreman supplies context in
its message and can dispatch Platform before sandbox preparation. Once the
sandbox is prepared, Platform has the same status, read, list, and search tools
as the foreman.

`br_get_work_item()` reads the current conversation's item without an ID.
`br_complete_work_item(summary)` completes that same item and returns its full state.
Briquettes checks the recorded foreman actor and session; another conversation's item
cannot be completed. `br_find_work_items()` still lists all retained items, and REST
reads still accept an item ID.

One work item belongs to one foreman conversation. Creation attaches the
configured repository and derives the caller's session from its JWT. Expert
messaging fails until that work item exists. The repository is not automatically
sent to experts; the foreman supplies the context each expert needs in the
message.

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

Caller/session identity is required, while JWT verification and caller-role
authorization remain deferred. Membership routing and deployment allowlists do
not add a verified security boundary. REST reads have no authentication
enforcement in this slice.

## Read work items

```sh
curl -sS http://localhost:8000/api/work-items
curl -sS http://localhost:8000/api/work-items/<work-item-id>
```

The collection returns all retained items without public filters or pagination.
Exact reads work after creation; collection visibility is eventually consistent.
Detail includes ticket/repository fields, owning foreman, expert sessions with
their task references, attribution, and completion. It does not copy transcripts
or expert statuses from kagent. There is no REST work-item creation endpoint; creating a conversation is separate. `GET
/healthz` checks the HTTP listener.

## Build and development

```sh
scripts/ci-go.sh
go build -o bin/briquettes ./cmd/api
```

Default checks run vet, tests, and race checks without Docker, live models, or
external services. A real-Temporal worker-restart smoke is opt-in; see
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
