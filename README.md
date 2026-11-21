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

[Canonical identities](config/agents/) live in this repository. Homelab installs
matching copies with their source revisions and configures agents, models,
harnesses, MCP, and egress. Prepared conversations retain their identities;
start fresh conversations when deploying these changed tool contracts.

## Run

Edit [config/briquettes.yaml](config/briquettes.yaml) for repository and expert
bindings. Briquettes does not provision repositories or agents.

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
| `BRIQUETTES_CONFIG` | Repository and expert bindings | `config/briquettes.yaml` |
| `BRIQUETTES_LISTEN_ADDRESS` | HTTP listener | `:8000` |

With an installed Temporal CLI, use `temporal server start-dev --namespace
briquettes`. Alternatively, `docker compose up --build` runs the
application and persistent development Temporal. Configure a reachable kagent
gateway first. Completion callbacks are not required by this first cut.

## Agent contract

| Tool | Foreman | Experts |
| --- | --- | --- |
| `create_work_item` | Yes | |
| `find_work_items` | Yes | |
| `get_work_item` | Yes | |
| `send_triage_message` / `get_triage_response` | Yes | |
| `send_research_message` / `get_research_response` | Yes | |
| `send_spec_message` / `get_spec_response` | Yes | |
| `send_implement_message` / `get_implement_response` | Yes | |
| `send_review_message` / `get_review_response` | Yes | |
| `complete_work_item` | Yes | |

Configure all five bindings under `experts` in
[briquettes.yaml](config/briquettes.yaml): `triage`, `researcher`, `spec`, `implement`,
and `review`. Each specifies its namespace and agent name. Briquettes freezes these
bindings when creating an item.

`get_work_item()` reads the current conversation's item without an ID.
`complete_work_item(summary)` completes that same item and returns its full state.
Briquettes checks the recorded foreman actor and session; another conversation's item
cannot be completed. `find_work_items()` still lists all retained items, and REST
reads still accept an item ID.

One work item belongs to one foreman conversation. Creation attaches the
configured repository and derives the caller's session from its JWT. Expert
messaging fails until that work item exists. The repository is not automatically
sent to experts; the foreman supplies the context each expert needs in the
message.

`send_triage_message(message)` returns `response_id` after acceptance and
durable reference recording. `get_triage_response(response_id)` returns status
and the selected expert answer. Each expert has a separate continuing session;
successive messages reuse it. All five tool pairs follow this send/read pattern.
The foreman polls the matching read tool until the response resolves; responses
are not pushed into its conversation. Responses are free-form information for
the foreman, and task completion does not complete a work item. The foreman uses
the explicit completion tool.

MCP descriptions and schemas explain tool usage. Identities define roles and
ownership; this slice adds no skills. Experts have no work-item or
external-system tools. Researcher, spec, implement, and review are initial
conversation-only roles: they assess supplied context and propose answers,
specifications, changes, or findings. They cannot inspect repositories, edit
files, or execute checks. Caller/session identity is required, while JWT
verification and caller-role authorization remain deferred. Tool allowlists
determine exposure. REST reads have no authentication enforcement in this slice.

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
