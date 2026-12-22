# How Briquettes works

Briquettes coordinates work on a discovered repository. A work item holds
the goal, the assigned team, and their conversation links. The Foreman delegates
work to experts. Briquettes manages delivery, notifications, and access to a shared
sandbox. The agent platform manages execution and conversation history.

## Deployment resources

The Helm chart deploys the API, catalogue controller, and Briquettes MCP registration.
Operators configure native Agent resources and sandbox templates in kagent.
Substrate creates and manages worker Pods. An installation can share a
WorkerPool between Agents and sandboxes.

See the [chart guide](../charts/briquettes/README.md) for Briquettes configuration.

## Request middleware

`internal/server.New` registers routes on separate browser and machine
listeners. Both listeners log requests, limit API request bodies, and expose
a health check.

| Route | Responsibility |
| --- | --- |
| Workspace, REST, A2A, and streams | Authenticate the browser session, check request origin and user identity, renew the session, and set the request deadline. |
| Sign-in and OAuth | Set cache and referrer headers and verify the login challenge. |
| Machine MCP | Authenticate the calling agent and its conversation. |
| Machine response webhook | Authenticate delivery against the registered work item, delegation, and provider task. |

OpenAPI validation runs after authentication for REST and webhook requests.
HTTP handlers translate service results into the generated response types.
MCP tools return application results directly. A2A uses the SDK JSON-RPC binding.
The transport boundary logs unexpected errors and returns public error messages.
Expected validation, missing-resource, and cancellation errors require no error
log. After streaming starts, subscription failures produce a generic stream
event. Write failures stop the stream.

The kagent adapter resolves names in the configured namespace.
Authentication identifies callers independently of work items. The application
service checks the caller against the recorded assignment before it permits
an operation. The kagent configuration controls which tools agents can call.

## Workspace and client boundary

Users sign in through the configured GitHub App. Briquettes checks direct
membership in the configured team. SCS manages browser sessions and OAuth login
challenges in PostgreSQL. See the
[browser task contract](workflow-contract.md#browser-task-api) and
[session storage](operations/storage-and-recovery.md#browser-sessions).

Machine requests use signed JWTs. The JWX library verifies agent and webhook
tokens with the issuer's signing keys. The verified identity enters the request
context. Work item creation and closure record the responsible actor.

The egress gateway supplies GitHub installation credentials to GitHub MCP and
to Git in the sandbox through header replacement. Briquettes reads the current installation token from a mounted Secret for repository
discovery and lookup. An external issuer can refresh these credentials in a Secret. See the [chart guide](../charts/briquettes/README.md).

The web application uses Ember, TypeScript, Joinery, and the Embroider/Vite build.
Go serves the built assets and API from the same origin. The release container
requires no Node.js runtime. The Vite development proxy preserves this API boundary.

All clients use A2A messages, tasks, and context IDs. The conversation service
checks context and task membership before it permits provider operations.
The provider keeps the execution history. Briquettes provides bounded views of this
history for the workspace.

The browser separates these responsibilities:

- The Ember conversation route owns the session for the selected conversation.
  The child route selects an individual task.
- The `reads` service manages Query Core observers and cached workspace data.
- The conversation session reconciles task updates with the cache. It starts
  and stops subscriptions as the selected scope changes.
- The `delivery` service keeps message identity and recovery state across route
  changes. The composer keeps drafts independently of task history.
- Joinery controls manage presentation and interaction. Briquettes groups transcript
  entries and links tasks to work items.

See [workspace recovery](operations/storage-and-recovery.md#workspace-recovery)
for message delivery and draft recovery. See [browser task subscriptions](events.md#browser-task-subscriptions)
for live updates.

## Ownership and tools

One API process hosts HTTP, MCP, and River workers. Helm deploys the catalogue
controller separately. This controller maintains a namespace-scoped projection
of kagent resources and tool advertisements in PostgreSQL. Only the elected
leader updates the projection.

| Package | Responsibility |
| --- | --- |
| `auth` | Authenticate users and agents. |
| `config` | Validate deployment settings and remote Agent references. |
| `repositories` | Discover repositories and manage repository assignments. |
| `teams` | Manage Agent teams and validate their capabilities. |
| `actors` | Record actor identities for attribution. |
| `agents` | Maintain the Agent and sandbox template catalogue. |
| `workitems` | Create and close work items, and retain team and conversation relationships. |
| `delegations` | Send expert messages, process response events, and schedule notifications. |
| `sandboxes` | Prepare and delete sandboxes, and control access to the shared checkout. |
| `conversations` | Check membership, read history, deliver notices, and cancel conversations. |
| `jobs` | Define durable operations, schedules, and provider lock contracts. |
| `jobs/postgres` | Register River workers, insert jobs, and serialize provider calls across replicas. |
| `pkg/pgxtx` | Carry a pgx transaction across calls that share a connection pool. |
| `postgres` | Open the database pool, manage transactions, and run migrations. |

`cmd/api` constructs the dependencies and registers job handlers.
HTTP and MCP handlers depend on application service interfaces. Application
services depend on repository and provider interfaces. This structure lets tests
substitute external I/O.

Commands load the state necessary to enforce work item rules. Queries read
bindings or assemble workspace views. Application services control transactions.
Repositories and job inserts share the initiating transaction for atomic changes.
Provider calls run outside that transaction.

### kagent adapters

`cmd/api` opens shared control and A2A gateway connections through
`internal/kagent`. Each feature's `kagent` adapter translates application
operations into provider operations.

| Package | Responsibility |
| --- | --- |
| `agents/kagent` | Read Agents and Harnesses. |
| `workitems/kagent` | Create agent sessions. |
| `delegations/kagent` | Send messages, read task outcomes, and interpret response webhooks. |
| `conversations/kagent` | Read history, deliver notices, cancel tasks, and enforce browser A2A scope. |
| `sandboxes/kagent` | Prepare and delete sandbox environments and operate on files and processes. |

The operation that opens a provider session connection also releases it.
Shutdown drains workers before it closes the shared connections and database pool.

Each Agent pairs a Harness with a template. Agent configuration defines its
prompts, skills, and tool bindings. Briquettes registers its [tools](workflow-contract.md#briquettes-tools)
through MCP.

## Durable coordination

Creation saves the work item and team assignment before it allocates the
Foreman conversation. Briquettes records the conversation link before it returns
the item to the client. A retry can use the saved assignment and request ID.

Briquettes inserts an expert request and its dispatch job in one transaction. The
worker records the expert conversation before it sends the first message. Each
later message uses the same conversation. The worker records send intent before
it contacts kagent. It preserves submission order within the work item.

Briquettes stores the provider references for each delegation. The provider keeps
the answer and history. Response webhooks schedule notices to the Foreman.
See [response notifications](events.md).

Completion and cancellation close the work item and schedule sandbox cleanup.
A cancellation also schedules conversation cleanup. The work item outcome is
independent of the cleanup result. See
[completion and cancellation](workflow-contract.md#stored-record-completion-and-cancellation).

## Discovery and recovery boundaries

The PostgreSQL records make committed work item and conversation relationships
available across API replicas. Briquettes keeps transient provider connections and
browser presentation state separate from those records.

A worker can resume saved work after a restart. Briquettes does not automatically
repeat an operation when the provider might already have accepted it. See
[storage and recovery](operations/storage-and-recovery.md) for persistence,
retries, and recovery procedures.

## Shared sandbox

Briquettes saves the assigned sandbox template with the repository binding at creation. It allocates a sandbox only on request.
A background worker obtains the current clone URL by repository ID. It creates
the sandbox, clones the retained branch, and saves
provider references for recovery. All recorded participants share the same
checkout subject to their tool permissions.

The sandbox service controls access. The worker coordinates preparation and
deletion through durable jobs. See the
[sandbox contract](workflow-contract.md#sandbox-preparation-and-tools) for
lifecycle and access rules.

The sandbox has its own network grants. Expert integrations operate in their
agent sessions. Operators configure the sandbox network grants for repository
access and development dependencies in kagent.

Briquettes uses the provider's file and process APIs for sandbox tools. It formats
file reads and applies exact text edits. The guest retains command state and
output. Briquettes can observe or cancel a process from any API replica.
See [file and command behavior](workflow-contract.md#file-and-command-behavior).

## Agent directory and profiles

The Workspace reads the Agent and sandbox template catalogue from PostgreSQL. The catalogue
controller watches Agents, Harnesses, AgentTemplates, ModelConfigs, EgressPolicies,
SandboxTemplates, and labelled prompt ConfigMaps. It also reads advertised tools from kagent
once per minute. A discovery failure leaves the previous inventory available.

The catalogue uses resource UIDs as stable Agent and sandbox template IDs. Profile reads
assemble related records from one database snapshot without contacting providers.
See the [catalogue contract](workflow-contract.md#agent-catalogue-reads)
and [catalogue recovery](operations/storage-and-recovery.md#agent-catalogue).
