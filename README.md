# Briquettes

Briquettes coordinates work items across agents through an explicit execution and result contract. [Temporal](https://docs.temporal.io/) owns durable coordination and work-item state. [kagent](https://kagent.dev/) is the current agent-execution substrate, accessed through Briquettes's [agent client](internal/kagent/client.go).

Submit a goal and a configured repository name. An orchestrator agent decides whether to delegate an assignment or complete the item. Briquettes dispatches assignments, attaches validated results to the work item, and returns the updated item to the orchestrator's existing conversation.

```text
Work item → orchestrator → delegated agent → attached result → orchestrator
                                                               ↓
                                                        completed work item
```

One process serves the REST API and completion webhooks and runs a Temporal worker. Application replicas share durable state through Temporal. Agent conversations and tool output remain in kagent. The application currently provides a backend API; there is no frontend.

## Requirements

- Go **1.27.3** for local development.
- A Temporal service with the configured namespace.
- A kagent **v1.0.0** gateway, with configured agents and HTTP/2 gRPC plus HTTP Agent Card access.
- A Briquettes callback URL reachable from kagent and permitted by its callback policy.

For installing and operating those dependencies, use [Temporal's documentation](https://docs.temporal.io/) and [kagent's documentation](https://github.com/kagent-dev/kagent/tree/v1.0.0/docs). This repository documents Briquettes's integration contracts and configuration.

## Run

Edit [config/briquettes.yaml](config/briquettes.yaml) to use your repositories and agent resources. The checked-in configuration is a starting point; Briquettes does not provision those repositories or agents.

```sh
cp .env.example .env
# Edit the endpoints in .env, then export them:
set -a
. ./.env
set +a
go run ./cmd/api
```

Briquettes reads these settings:

| Setting | Purpose | Default |
| --- | --- | --- |
| `KAGENT_URL` | kagent gateway endpoint | Required |
| `BRIQUETTES_CALLBACK_URL` | Externally reachable base URL for Briquettes's completion webhooks | Required |
| `TEMPORAL_ADDRESS` | Temporal frontend address | `localhost:7233` |
| `TEMPORAL_NAMESPACE` | Temporal namespace for work items | `briquettes` |
| `BRIQUETTES_CONFIG` | Repository and agent configuration file | `config/briquettes.yaml` |
| `BRIQUETTES_LISTEN_ADDRESS` | HTTP listen address | `:8000` |

For a local development Temporal service, install [Temporal CLI](https://github.com/temporalio/cli/releases/tag/v1.10.0) and run:

```sh
temporal server start-dev --namespace briquettes
```

Alternatively, `docker compose up --build` starts Briquettes and a persistent development Temporal service. Set `KAGENT_URL` and `BRIQUETTES_CALLBACK_URL` in `.env` first. Inside containers, `localhost` refers to that container; use reachable service routes or `service-07.example.invalid` for a host gateway. A local port-forward to kagent does not make Briquettes reachable from kagent: callbacks need a working return route.

## Agent contract

Briquettes expects the agent execution boundary to support discovery, asynchronous submission, and authoritative task reads:

1. Discover configured agents and their descriptions so the orchestrator can choose an allowed logical agent.
2. Accept an invocation without waiting for execution, returning task and conversation references. Continuations use the existing orchestrator conversation.
3. Deliver a correlated completion webhook to Briquettes. Briquettes signals Temporal and fetches the task separately; the webhook itself is not the result.
4. Return the completed answer for application validation. Briquettes records the fetch result durably before applying it and dispatching any next invocation.

The kagent client currently implements this through A2A. Provider task/session references remain private; work items expose Briquettes's own identities. Briquettes selects kagent resources explicitly by namespace/name in [configuration](config/briquettes.yaml), not by the namespace where Briquettes runs. See [callbacks](docs/events.md) for correlation and destination-policy requirements.

Each orchestrator turn returns exactly one decision:

```json
{"action":"delegate","agent":"researcher","instructions":"A self-contained assignment."}
```

or:

```json
{"action":"complete","summary":"The final outcome."}
```

A delegated agent returns a report:

```json
{"summary":"The assignment result."}
```

Briquettes supplies these result instructions and validates ordinary JSON answers against application-owned JSON Schemas and domain rules. No Briquettes MCP binding or kagent template output schema is required. The full [agent result contracts](docs/workflow-contract.md#agent-result-contracts) define accepted fields, validation, and limits.

Agents retain their configured standing instructions and tool permissions. A Briquettes assignment does not replace their identity or restrict their tools.

**Deploy on a trusted network.** Briquettes's REST and callback endpoints currently have no authentication. Authentication and callback identity verification are not implemented.

## Submit and read work items

Replace `my-repo` with a repository name from your configuration:

```sh
curl -sS http://localhost:8000/api/work-items \
  -H 'Content-Type: application/json' \
  -d '{"title":"Investigate a problem","description":"Investigate the supplied context and report your findings: ...","repository":"my-repo"}'
# {"work_item_id":"..."}
curl -sS http://localhost:8000/api/work-items/<work-item-id>
```

Submission returns HTTP 202 after Temporal accepts the workflow. Read the work item by ID to see its delegations, attached reports, and final summary. Reads remain available after completion while Temporal retains the workflow history. `GET /healthz` checks the HTTP listener.

Work items run independently and may execute concurrently. Within one item, agent invocations are sequential and share a budget of five calls. See [workflow contracts](docs/workflow-contract.md) for current limits.

## Build and deployment

The [Dockerfile](Dockerfile) and [CI workflow](.github/workflows/ci.yml) define container builds and releases. Supply your configuration and the connection settings above when deploying. See [storage and recovery](docs/operations/storage-and-recovery.md) for operational limits and retention requirements.

## Development

```sh
scripts/ci-go.sh
```

Default verification runs vet, tests, and race checks without external infrastructure or model calls. An opt-in smoke test uses real Temporal with fake agents; see [development](docs/development.md) for setup and commands.

See [architecture](docs/how-it-works.md), [workflow contracts](docs/workflow-contract.md), [callbacks](docs/events.md), and the [OpenAPI contract](api/openapi.yaml) for Briquettes's behavior and interfaces.
