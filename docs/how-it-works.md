# How briquettes works

The API resolves a configured repository workflow, validates its inputs and saves
a plan plus a frozen execution snapshot before starting Temporal. The orchestrator
walks that frozen graph. Workers perform the configured steps through typed
activities. The API also collects observations and serves the dashboard.

## Package and process boundaries

```mermaid
flowchart LR
  Client[HTTP / A2A client] --> Transport
  subgraph APIProcess[API process]
    Transport[api/handlers REST and A2A] --> Application[api/services/executions]
    Transport --> CatalogService[api/services/catalog]
    CatalogService --> Catalog
    Composition[api composition and middleware] --> Transport
    Composition --> Dashboard[api/dashboard]
    Application --> Catalog[workflows/catalog]
    Catalog --> Definition[workflows/definition]
    Application --> ExecutionRepository[api/repositories/executions]
    Application -->|Engine interface| EngineAdapter[api/adapters/temporal]
    EventServices[events ingestion / queries / processing] --> EventRepository[api/repositories/events]
    Transport --> EventServices
    Database[api/database connection and migrations] --> PostgreSQL
    Collector[events/temporal collector] --> EventServices
  end
  ExecutionRepository --> PostgreSQL[(Application PostgreSQL)]
  EventRepository --> PostgreSQL
  EngineAdapter -->|start / observe / cancel| Temporal[Temporal service]
  Collector -->|discover / read history| Temporal
  subgraph OrchestratorProcess[Orchestrator process]
    Graph[workflows/orchestrator] --> Executors[registered step executors]
  end
  Temporal -->|workflow tasks| Graph
  Executors -->|schedule activities| Temporal
  subgraph WorkerProcess[Worker process]
    Host[worker host] --> Activities[typed step activities]
    Host --> GitActivities[codevisit Git activities]
    GitActivities --> Git[generic pkg/git commands]
    Activities --> Invocation[agentinvocation / agent / harness]
    Invocation --> Capture[capture outbox / factoryclient]
  end
  Temporal -->|activity tasks| Host
  Capture -->|authenticated HTTP publication| EventServices
```

The boxes show process ownership, not a second orchestration layer. The orchestrator
schedules activities through Temporal; it does not call worker activity methods
directly. Worker publications reach the API over HTTP, and only the API opens
application PostgreSQL. Temporal has its own persistence, outside this application
database boundary. API, orchestrator and worker composition roots register the
concrete step contracts/dependencies needed by their process.

Executable roots under `cmd` construct dependencies and own resource closure.
`internal/worker` owns Temporal admission, execution context and shutdown. It stops
accepting work and joins admitted calls before dependent resources are closed.
Only the API runtime opens the application database. `migrate` and
`events-reprocess` are explicit maintenance commands that also access it.

`internal/workflows` contains catalog, definition, plans, executions, orchestrator
and concrete steps. The orchestrator retains its name and graph responsibility.
Generic Git/process primitives live in `pkg/git` and `pkg/process`; GitHub URL/SHA
values live in `pkg/github`. Candidate preparation, publication and recovery belong
to the shared workflow component `workflows/steps/codevisit`.

Agent settings and their validation/resolution live in `internal/agent/config`.
The catalog imports this child package without importing the agent executor or
native harness implementation. Shared bearer protocol/credential setting names
live in `internal/api/auth`; API middleware and outgoing clients use the child
package without making clients import the API server implementation.

## Workflow, plan and execution

A workflow is a reusable definition with declared inputs, steps and routes. A plan
records submitted intent. An execution records a frozen resolved snapshot and its
result; multiple executions may reference one plan. The API application service
under `internal/api/services/executions` owns submission, status, cancellation and detail
presentation. HTTP handlers under `internal/api/handlers/rest` and `a2a` translate transport types
into those operations. The catalog service owns configured repository/workflow
listing, ordering and pagination. The application-owned `Engine` interface exposes
start, observe, cancel and health operations. `internal/api/adapters/temporal`
implements it with SDK calls; the services do not depend on Temporal client types.
This boundary does not change workflow scheduling, activity registration or retries.

`internal/api/repositories/executions` owns atomic plan/execution submission and
execution/detail reads. `repositories/events` owns ingestion, collection checkpoints
and publication, including every projection written in its transaction. Both use
the caller-owned pool and a shared transactional publication counter; neither closes
it. `internal/api/database` contains connection infrastructure and migrations.
The API root only composes handlers, middleware and the embedded dashboard.

Catalog resolution supplies repository URL/base branch only through declared
inputs. Workflow input validation checks required/defaulted strings and rejects
unknown inputs. Registered step contracts validate bindings, typed values and
outputs. Missing required step configuration fails explicitly. There is no hidden
review-loop wiring or role-based prompt switch in the generic agent.

See [the workflow contract](workflow-contract.md) and the
[software-change template](../config/workflow-templates/software-change.yaml).

## Steps, activities and agents

Each package under `internal/workflows/steps` owns its input/result types,
validation, executor, activity registration and phase metadata. Agent-backed steps
also own prompt construction, response schema and answer acceptance. The packages
are `implement`, `review`, `report`, `githubci` and `githubpr`.

A step receives the dependencies required to execute its responsibility. Steps
compose through typed bindings: review feedback or CI diagnostics can satisfy an
implementation input, while candidate references carry an exact published SHA.
The shared registry knows contracts and dispatch mechanics rather than business roles.

A step is a graph node. An activity is a Temporal retry boundary within that
step. Implementation and review use checkout → agent → commit → push. Their
private sequence is shared without making those phases public YAML operations.
Report has its own invocation/publication lifecycle. PR creation and CI inspection
are standalone steps and use GitHub/Git support through their explicit dependencies.

`workflows/steps/codevisit` owns the published `CandidateRef` contract, preparation,
commit/push recovery, phase activity envelopes, receipts/leases and Temporal error
mapping. It uses `pkg/git` for commands and `pkg/github` for repository/SHA values.
There is no intermediate `internal/gitops` package. Checkout, commit and push
remain implementation phases of implementation/review, rather than public YAML
step types. CI and PR steps consume the explicit published candidate contract.

The generic `internal/agent` accepts a complete prompt, schema and runtime/directory
settings. Task title and description belong to the steps that use them. The
`workflows/agentinvocation` briquettes supplies capture and heartbeat around one call;
the caller owns its workspace lease and response acceptance.

## Retry and workspace lifecycle

A new step visit receives a fresh directory. A retry addresses the same
`(execution_id, owner_id, step_id, visit)` workspace, so partial edits and recovery
records survive. Native agent sessions are fresh per invocation. Worker volumes
remain private; workers exchange published candidates rather than filesystem paths.

Checkout pins the candidate before agent execution. Agents leave edits uncommitted.
Once an answer is durably accepted, commit and push retry independently without
rerunning the model. A prepared commit intent identifies the same commit after a
lost reply. Unexpected edits or remote branch movement fail instead of overwriting
work. PR creation reconciles a matching open PR after an uncertain response.

```mermaid
sequenceDiagram
  participant E as Step executor
  participant T as Temporal
  participant G as Shared Git activities
  participant A as Owning agent activity
  E->>T: Schedule checkout
  T->>G: Acquire lease and prepare candidate
  G-->>T: Pinned candidate; release lease
  E->>T: Schedule agent activity
  T->>A: Acquire same visit lease
  A->>A: Verify checkout; invoke fresh agent session
  A->>A: Validate answer; persist acceptance
  A-->>T: Accepted answer; release lease
  Note over E,A: Acceptance is not step completion
  E->>T: Schedule commit
  T->>G: Recover or create accepted commit
  G-->>T: Committed candidate; release lease
  E->>T: Schedule push
  T->>G: Reconcile and publish exact SHA
  G-->>T: Published candidate; release lease
  E->>E: Validate final result and route outcome
```

Every activity acquires/releases its own lease. A retry of a phase reuses its visit
identity and recovery records. Cancellation joins the native subprocess before
releasing its lease; worker shutdown joins admitted calls before closing capture
storage. A commit/push retry does not repeat an accepted model invocation.

Infrastructure retries, polling and graph revisions are distinct. An activity
retry repeats an effect within the visit; a polling timer repeats an inspection;
a configured route creates the next visit. Limits and their outcome routes belong
to workflow configuration. CI inspects an exact candidate and echoes it in results.
Review may publish a new candidate, so earlier CI does not certify its output SHA;
a post-review CI step remains a workflow decision.

## Events and presentation

Worker capture sends immutable originals through an outbox to the API.
`internal/events/temporal` collects workflow/activity observations and interprets
phases through registered metadata. This collector is separate from the command
adapter under `internal/api/adapters/temporal`. An accepted agent answer is not
step completion; the backend read model does not control execution outcomes.

Captured originals and normalized observations update a persisted application
read model. The browser receives that state and agent output through one SSE
connection; engine correlation stays internal. See [execution state and output](events.md)
for visit identities, capture status, cursor behavior and occurrence ordering.

Delivery uses HTTP and PostgreSQL with a private worker outbox. The API is the
single central ingestion owner; a broker is not currently part of this boundary.
Provider transforms retain immutable source bytes separately from interpreted
records so normalization can be corrected without losing original evidence.
The [parser evaluation](research/2026-10-21-agentexec-review.md) records why a
previously considered dependency was not adopted.

## Verification

The Go suite covers typed contracts, graph dispatch, synthetic step registration,
resource shutdown, event projection and database atomicity. Focused repository I/O
tests remain with the repositories. Cross-layer HTTP/database, capture-processing
and workflow/Git scenarios live in `tests/integration`, using PostgreSQL 17 through
Testcontainers where needed.
Dashboard checks cover routing and presentation. Opt-in Compose scenarios exercise
the mock workflow, recovery and Temporal replay without model or GitHub credentials.
Run `go test -p 1 ./...` with Docker available for database tests;
`scripts/ci-integration.sh` runs the isolated Compose suite.
