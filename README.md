# Briquettes

Briquettes is an Agentic Software Factory. Start a conversation with its
foreman in kagent. The foreman creates a work item, messages the available
experts, retrieves their responses, and explicitly completes the item when the
goal is met.

One process hosts native MCP at `/mcp`, read-only work-item REST routes, and a
Temporal worker. Temporal retains work-item state and conversation/task
references; kagent retains execution state, answers, and transcripts.

## Requirements

- The Go version pinned in [go.mod](go.mod).
- A Temporal service with the configured namespace.
- A kagent gateway compatible with the pinned client.
- Dedicated agents with the identities and tool allowlists described below.

[The Helm chart](charts/briquettes/README.md) packages Briquettes, its agent team,
MCP bindings, worker pool, and sandbox template for Flux. Supply repositories,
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

With an installed Temporal CLI, use `temporal server start-dev --namespace
briquettes`. Alternatively, `docker compose up --build` runs the
application and persistent development Temporal. Configure a reachable kagent
gateway and a Briquettes origin that kagent can reach. Use HTTPS for the webhook
origin. For development, set kagent's `config.push.allowHttp` for HTTP or
`config.push.allowPrivateNetworks` for private addresses.

## Agent contract

All Briquettes MCP tools use the `br_` prefix.

| Tool | Foreman | Experts |
| --- | --- | --- |
| `br_create_work_item` | Yes | |
| `br_find_work_items` | Yes | |
| `br_get_work_item` | Yes | |
| `br_send_spec_message` / `br_get_spec_response` | Yes | |
| `br_send_implement_message` / `br_get_implement_response` | Yes | |
| `br_send_review_message` / `br_get_review_response` | Yes | |
| `br_complete_work_item` | Yes | |
| `br_request_sandbox` | Yes | |
| `br_get_sandbox` | Yes | Yes |
| `br_sandbox_read_file` | Yes | Yes |
| `br_sandbox_list_files` / `br_sandbox_grep_file` | Yes | Yes |
| `br_sandbox_write_file` / `br_sandbox_edit_file` | | Yes |
| `br_sandbox_bash` | | Yes |

Configure all three bindings under `experts` in
[briquettes.yaml](config/briquettes.yaml): `spec`, `implement`,
and `review`. Each specifies its namespace and agent name. Briquettes freezes these
bindings when creating an item.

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

See the tool contracts for [expert messaging](docs/workflow-contract.md#messaging-and-responses)
and [sandbox preparation](docs/workflow-contract.md#sandbox-preparation-and-tools).

MCP descriptions and schemas explain tool usage. Experts can use the shared
sandbox's local-style `br_sandbox_*` tools after preparation. Briquettes resolves it from
the owning foreman and recorded expert conversations; no sandbox IDs are passed
in tool calls. The foreman can inspect sandbox status, list/search files and read them. The six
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
or expert statuses from kagent. There is no REST creation endpoint. `GET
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
