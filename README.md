# Briquettes

Briquettes is an Agentic Software Factory. Start a conversation with its
foreman in kagent. The foreman creates a work item, messages the triage expert,
retrieves its response, and explicitly completes the item when the goal is met.

One process hosts native MCP at `/mcp`, read-only work-item REST routes, and a
Temporal worker. Temporal retains work-item state and conversation/task references;
kagent retains execution state, answers, and transcripts.

## Requirements

- The Go version pinned in [go.mod](go.mod).
- A Temporal service with the configured namespace.
- A kagent gateway compatible with the pinned client.
- Dedicated agents with the identities and tool allowlists described below.

[Canonical identities](config/agents/) live in this repository. Homelab installs
matching copies with their source revisions and configures agents, models,
harnesses, MCP, and egress. Prepared conversations retain their identities; start
fresh conversations when deploying these changed tool contracts.

## Run

Edit [config/briquettes.yaml](config/briquettes.yaml) for repository and triage bindings.
Briquettes does not provision repositories or agents.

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
| `TEMPORAL_ADDRESS` | Temporal frontend | `localhost:7233` |
| `TEMPORAL_NAMESPACE` | Work-item workflow namespace | `briquettes` |
| `BRIQUETTES_CONFIG` | Repository and triage bindings | `config/briquettes.yaml` |
| `BRIQUETTES_LISTEN_ADDRESS` | HTTP listener | `:8000` |

With an installed Temporal CLI, use
`temporal server start-dev --namespace briquettes`. Alternatively,
`docker compose up --build` runs the application and persistent development
Temporal. Configure a reachable kagent gateway first. Completion callbacks are
not required by this first cut.

## Agent contract

| Tool | Foreman | Triage |
| --- | --- | --- |
| `create_work_item` | Yes | |
| `find_work_items` | Yes | |
| `get_work_item` | Yes | |
| `send_triage_message` | Yes | |
| `get_triage_response` | Yes | |
| `complete_work_item` | Yes | |

One work item belongs to one foreman conversation. Creation attaches the configured
repository and derives the caller's session from its JWT. Expert messaging fails
until that work item exists. The repository is not automatically sent to triage;
the foreman supplies the context it needs in the message.

`send_triage_message(message)` returns `response_id` after acceptance and durable
reference recording. `get_triage_response(response_id)` returns status and the
selected expert answer. Successive messages reuse the same expert session.
Responses are free-form information for the foreman, and task completion does not
complete a work item. The foreman uses the explicit completion tool.

MCP descriptions and schemas explain tool usage. Identities define roles and
ownership; this slice adds no skills. Triage has no work-item or external-system
tools. Caller/session identity is required, while JWT verification and caller-role
authorization remain deferred. Tool allowlists determine exposure. REST reads
have no authentication enforcement in this slice.

## Read work items

```sh
curl -sS http://localhost:8000/api/work-items
curl -sS http://localhost:8000/api/work-items/<work-item-id>
```

The collection returns all retained items without public filters or pagination.
Exact reads work after creation; collection visibility is eventually consistent.
Detail includes ticket/repository fields, owning foreman, expert sessions with
their task references, attribution, and completion. It does not copy transcripts
or expert statuses from kagent. There is no REST creation endpoint.
`GET /healthz` checks the HTTP listener.

## Build and development

```sh
scripts/ci-go.sh
go build -o bin/briquettes ./cmd/api
```

Default checks run vet, tests, and race checks without Docker, live models, or
external services. A real-Temporal worker-restart smoke is opt-in; see
[development](docs/development.md).

See [architecture](docs/how-it-works.md), [contracts](docs/workflow-contract.md),
[events](docs/events.md), [storage/recovery](docs/operations/storage-and-recovery.md),
and [OpenAPI](api/openapi.yaml). [CI](.github/workflows/ci.yml) and
[Dockerfile](Dockerfile) own release/build configuration.
