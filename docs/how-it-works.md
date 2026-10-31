# How briquettes works

The API resolves a configured repository workflow, validates its inputs and
saves a plan plus a frozen execution snapshot before starting Temporal. The
orchestrator walks that frozen graph. Workers perform the configured steps
through typed activities. The API also collects observations and serves the
dashboard.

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

The boxes show process ownership, not a second orchestration layer. The
orchestrator schedules activities through Temporal; it does not call worker
activity methods directly. Worker publications reach the API over HTTP, and only
the API opens application PostgreSQL. Temporal has its own persistence, outside
this application database boundary. API, orchestrator and worker composition
roots register the concrete step contracts/dependencies needed by their process.

Executable roots under `cmd` construct dependencies and own resource closure.
`internal/worker` owns Temporal admission, execution context and shutdown. It
stops accepting work and joins admitted calls before dependent resources are
closed. Only the API runtime opens the application database. `migrate` and
`events-reprocess` are explicit maintenance commands that also access it.

`internal/workflows` contains catalog, definition, plans, executions,
orchestrator and concrete steps. The orchestrator retains its name and graph
responsibility. Generic Git/process primitives live in `pkg/git` and
`pkg/process`; generic SSH/rsync transfer lives in `pkg/rsync`. GitHub URL/SHA values live in `pkg/github`. Candidate
preparation, publication and recovery belong to the shared workflow component
`workflows/steps/codevisit`.

Agent settings and their validation/resolution live in `internal/agent/config`.
The catalog imports this child package without importing the agent executor or
native harness implementation. Shared bearer protocol/credential setting names
live in `internal/api/auth`; API middleware and outgoing clients use the child
package without making clients import the API server implementation.

## Workflow, plan and execution

A workflow is a reusable definition with declared inputs, steps and routes. A
plan records submitted intent. An execution records a frozen resolved snapshot
and its result; multiple executions may reference one plan. The API application
service under `internal/api/services/executions` owns submission, status,
cancellation and detail presentation. HTTP handlers under
`internal/api/handlers/rest` and `a2a` translate transport types into those
operations. The catalog service owns configured repository/workflow listing,
ordering and pagination. The application-owned `Engine` interface exposes start,
observe, cancel and health operations. `internal/api/adapters/temporal`
implements it with SDK calls; the services do not depend on Temporal client
types. This boundary does not change workflow scheduling, activity registration
or retries.

`internal/api/repositories/executions` owns atomic plan/execution submission and
execution/detail reads. `repositories/events` owns ingestion, collection
checkpoints and publication, including every projection written in its
transaction. Both use the caller-owned pool and a shared transactional
publication counter; neither closes it. `internal/api/database` contains
connection infrastructure and migrations. The API root only composes handlers,
middleware and the embedded dashboard.

Catalog resolution supplies repository URL/base branch only through declared
inputs. Workflow input validation checks required/defaulted strings and rejects
unknown inputs. Registered step contracts validate bindings, typed values and
outputs. Missing required step configuration fails explicitly. There is no
hidden review-loop wiring or role-based prompt switch in the generic agent.

See [the workflow contract](workflow-contract.md) and the [software-change
template](../config/workflow-templates/software-change.yaml).

## Steps, activities and agents

Each registered step type owns its input/result types, validation, executor,
activity registration, and observation metadata. Workflow `type` selects that
contract; `id` identifies one configured instance. Agent step modules live under
`internal/workflows/steps/agent/{implement,review,report}` and own their prompt
construction, response schema, and answer acceptance.

A step receives the dependencies required to execute its responsibility. Steps
compose through typed bindings: review feedback or CI diagnostics can satisfy an
implementation input, while candidate references carry an exact committed SHA.
The shared registry resolves a type directly to its contract and executor. There
is no separate result-contract selector.

Each configured step invokes one business activity. Preparation, agent work,
commit, push, PR creation, and CI inspection are separate steps; the workflow
chooses their ordering and routing. Retries repeat only that step's activity.

`workflows/steps/codevisit` owns the `CandidateRef` contract and the public
`workspace.prepare`, `git.commit`, and `git.push` types. It also owns Git
recovery records, receipts/leases, and Temporal error mapping. It uses `pkg/git`
for commands and `pkg/github` for repository/SHA values. PR and CI steps consume
the published candidate chosen by the workflow.

The generic `internal/agent` accepts a complete prompt, schema and
runtime/directory settings. Task title and description belong to the steps that
use them. The `workflows/agentinvocation` briquettes supplies capture and heartbeat
around one call; the caller owns its workspace lease and response acceptance.

## Agent composition and placement

The factory's named harnesses own native settings, MCP configuration/tools and
native permissions. Named agents reference a harness plus provider/model/effort
and reusable instructions. The workflow step selects an agent, typed contract,
task inputs and workspace independently. A worker supplies its deployment
resources, credentials and actual OS/container permissions. It selects the
native adapter per activity, so Codex and Claude can use the same directory in
turn.

The catalog validates all references and freezes detached effective settings at
submission. Later configuration edits affect new executions. The worker resolves
credential values at invocation time. Agent instructions accompany the step's
typed prompt; workflow/repository task instructions retain their own role.

## Retry and workspace lifecycle

A workspace has identity `(execution_id, group, name)`. `workspace_group`
selects the worker's storage grouping; the workflow names individual
directories. Shared steps see the same tracked/untracked files across visits.
Different workspace names select separate directories. Metadata, native homes
and recovery receipts stay outside each checkout.

For each workspace-using step, the orchestrator creates a short-lived native
Temporal session. Temporal assigns the business worker; an identity activity in
that session returns its transfer address. Setup, Save and Cleanup run as
separate manager activities outside the session. The business activity runs in
it. One session per worker makes this whole step lifecycle exclusive; the next
step can land on another worker. Saved copies contain the whole execution/group,
including all named folders and native conversations. Non-workspace GitHub
steps keep ordinary queue dispatch.

`cmd/workspace-manager` composes `internal/workspacemanager` with the generic
`pkg/rsync` adapter and persistent storage. It never selects business workers or
executes tasks over SSH. `cmd/workspace-transfer` is an SSH forced command beside
each worker, sharing only that worker's working volume and coordinating copies
with its filesystem lock. The helper serves restricted rsync file transfers;
business workers continue polling Temporal and own their normal activity
results, retries, heartbeats and cancellation.

Each configured step schedules one business activity. For the shipped graph:

```mermaid
sequenceDiagram
  participant W as Workflow
  participant D as Pinned development worker
  participant G as GitHub worker
  W->>D: workspace.prepare in working
  W->>D: agent.implement using implementer
  D-->>W: Accepted answer and workspace
  W->>D: git.commit in working
  D-->>W: Exact committed candidate
  W->>D: git.push in working
  W->>G: github.pr.create
  W->>G: github.ci.inspect exact candidate
  G-->>W: Passed checks
  W->>D: agent.review using reviewer in working
  D-->>W: Approved answer
  Note over W,D: No implicit commit, push or CI after review
```

This is example configuration, not an engine-imposed sequence. Workflows may
omit publication, add checks, or explicitly prepare a clean named directory from
an exact local commit. Local clean preparation excludes dirty/untracked source
changes and requires no push. A new prepare visit authorizes destination
refresh; a retry of an old prepare never resets later work.

Every activity holds a workspace lease and joins its native process tree before
releasing it. Accepted answers and completed receipts reconcile lost replies
without another agent invocation. Commit intents and push reconciliation belong
to their explicit steps. An unchanged commit reuses HEAD; unexpected remote
movement fails without force push.

Fresh agent mode deletes its temporary home. Resume mode retains an exact native
ID and home per execution/workspace/step/effective runtime. Different steps keep
separate conversations even when they select the same agent and workspace. After
unfinished work, retry the same task/feedback against preserved files and
configured native history. No turn journal or custom recovery prompt is added.

Save collects stopped files after business success or terminal failure. Cleanup
runs only after Save succeeds, and the session then completes. A failed Save
retains the source; retries of collection do not rerun business work. A later step
restores the current saved state to its newly assigned worker. Save publishes
a replacement using the current immutable files as its rsync basis, then retires
the old payload. This applies after collected business failure as well as success.
The manager keeps the latest workspace after every execution outcome; scheduled
retention is separate future work. Native conversations and receipts move with
that workspace, while centrally published evidence retains its own lifetime. Worker loss during
an active session remains a session failure, rather than transparent activity
migration. See [storage and
recovery](operations/storage-and-recovery.md).

Infrastructure retries, polling and graph revisions remain distinct. Retries
repeat the same activity in the same visit. A polling timer repeats inspection
within its visit; a graph route creates the next visit. Workflow configuration
owns their limits. CI certifies only its exact SHA.

## Events and presentation

Worker capture sends immutable originals through an outbox to the API.
`internal/events/temporal` collects workflow/activity observations and
interprets direct step activities through registered metadata. Native Temporal
session management remains raw infrastructure history and creates no business
visits. This collector is separate from the command adapter under
`internal/api/adapters/temporal`. A successful typed agent activity can complete
its own visit; explicit Git steps complete separately. The backend read model
does not control execution outcomes.

Captured originals and normalized observations update a persisted application
read model. The browser receives that state and agent output through one SSE
connection; engine correlation stays internal. See [execution state and
output](events.md) for visit identities, capture status, cursor behavior and
occurrence ordering.

Delivery uses HTTP and PostgreSQL with a private worker outbox. The API is the
single central ingestion owner; a broker is not currently part of this boundary.
Provider transforms retain immutable source bytes separately from interpreted
records so normalization can be corrected without losing original evidence. The
[parser evaluation](research/2026-10-21-agentexec-review.md) records why a
previously considered dependency was not adopted.

## Verification

The Go suite covers typed contracts, graph dispatch, synthetic step
registration, resource shutdown, event projection and database atomicity.
Focused repository I/O tests remain with the repositories. Cross-layer
HTTP/database, capture-processing and workflow/Git scenarios live in
`tests/integration`, using PostgreSQL 17 through Testcontainers where needed.
Dashboard checks cover routing and presentation. Opt-in Compose scenarios
exercise the mock workflow, recovery and Temporal replay without model or GitHub
credentials. Run `go test -p 1 ./...` with Docker available for database tests;
`scripts/ci-integration.sh` runs the isolated Compose suite.
