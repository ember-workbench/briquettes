# How Briquettes works

Briquettes coordinates work on a discovered repository. A work item holds
the goal, the assigned team, and the conversation links. The Foreman delegates
work to Experts. Briquettes manages delivery, notices, and access to a shared
sandbox. The agent platform manages execution and conversation history.

## Deployment resources

The [Helm chart](../charts/briquettes/README.md) deploys the API, catalogue
controller, and Briquettes MCP registration. The API process hosts HTTP, MCP, and
River workers. kagent owns Agent and sandbox template configuration. Substrate
manages worker Pods. Agents and sandboxes can share a WorkerPool.

## Request middleware

[Server composition](../internal/server/server.go) separates browser and machine
listeners. The browser listener authenticates user sessions and checks request
origin and user identity. The machine listener authenticates MCP agents and
provider callbacks. REST runs OpenAPI validation after authentication.

Authentication establishes caller identity. The application checks that
identity against the saved assignment. kagent controls tool availability.
HTTP handlers translate service results into generated response types. MCP
returns application results and A2A uses the SDK JSON-RPC binding.

## Workspace and client boundary

Users sign in through the configured GitHub App. Briquettes checks direct team
membership. SCS stores sessions and login challenges in PostgreSQL. See the
[browser task contract](workflow-contract.md#browser-task-api) and
[session storage](operations.md#browser-sessions).

The egress gateway adds GitHub installation credentials to GitHub MCP and Git
requests from the sandbox. Briquettes uses the mounted credential for repository
discovery. See [GitHub installation token](../charts/briquettes/README.md#github-installation-token).

Go serves the Workspace and API from the same origin. The development proxy
preserves this boundary. For eligible pages, Go checks the browser session and
loads the initial data through the existing API reads. The private Veneer
sidecar renders the page with that data. Ember starts from the same data in the
HTML. If the sidecar is unavailable, Go can send the data with the browser shell.

The conversation route owns the selected conversation.
The [reads service](../web/app/services/reads.ts) owns the Workspace cache.
The [conversation session](../web/app/conversation-session.ts) reconciles
updates with that cache. The [delivery service](../web/app/services/delivery.ts)
retains message recovery state across route changes.

## Ownership and tools

[The API composition root](../cmd/api/) constructs services, adapters, and workers.
Application services own transactions. Repository updates and River job inserts
share the same transaction for work that must commit together. Calls to the
agent platform occur outside that transaction. Commands enforce work item
rules. Queries assemble views from saved relationships and provider reads.

Application services depend on repository and provider interfaces.
[Go verification](../scripts/ci-go.sh) checks the dependency boundary.

### kagent adapters

Each feature's kagent adapter translates application operations into provider
operations. [Connection composition](../internal/kagent/connections.go) owns
shared control and A2A gateway connections. The operation that opens a provider
session connection releases it. Shutdown drains workers before closing shared
connections and the database pool.

Agent configuration defines its prompts, skills, and tool bindings. Briquettes
registers its own [tools](workflow-contract.md#briquettes-tools) through MCP.

## Durable coordination

Briquettes stores work item, assignment, and provider references in PostgreSQL.
These records let replicas resume coordination after a restart. The provider
keeps the answer and history. Briquettes records intent before provider dispatch
and preserves submission order within a work item. Recovery depends on which
steps Briquettes can confirm. See [storage and recovery](operations.md).

## Shared sandbox

The assigned participants share one checkout, subject to their tool permissions.
The sandbox worker coordinates preparation and deletion through durable jobs.
The provider retains file and process state. Any API replica can observe or
cancel a command. See the [sandbox contract](workflow-contract.md#sandbox-preparation-and-tools).

The sandbox uses its own network grants. Expert integrations operate in their
agent sessions. Configure grants for repository access and development
dependencies in kagent.

## Agent directory and profiles

The catalogue controller projects namespace-scoped resources and tool
advertisements into PostgreSQL. Only the elected leader updates the projection.
Discovery failures leave the last inventory available. Profile reads assemble
related records from a database snapshot. See the [catalogue contract](workflow-contract.md#agent-catalogue-reads)
and [catalogue recovery](operations.md#agent-catalogue).
