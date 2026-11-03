# How briquettes works

The API resolves a configured repository workflow, validates its inputs and
saves a plan plus a frozen execution snapshot before starting Temporal. The
orchestrator walks that frozen graph. Workers perform the configured steps
through typed activities. The API also collects observations and serves the
dashboard.

## Processes and ownership

```mermaid
flowchart LR
  Client[Dashboard / HTTP / A2A] --> API[API]
  API --> Database[(Application PostgreSQL)]
  API --> Artifacts[(Uploaded originals / reports)]
  API --> Temporal[Temporal]
  Temporal --> Orchestrator[Graph orchestrator]
  Orchestrator -->|schedule activities| Temporal
  Temporal --> Worker[Business workers]
  Worker -->|capture / reports over HTTP| API
  Temporal --> Manager[Workspace manager]
  Manager --> Saved[(Saved execution files)]
  Manager -->|SSH / rsync| Helper[Restricted helper beside worker]
  Helper --> Working[(Worker working files)]
  Worker --> Working
```

Temporal dispatches workflow and activity tasks. The orchestrator schedules
activities through Temporal; workers perform their effects. The manager transfers
files, while workers own business execution. Only the API runtime opens
application PostgreSQL; Temporal has separate persistence. `migrate` and
`events-reprocess` are explicit maintenance commands that also access the
application database.

Executable roots under `cmd` construct dependencies, register process-specific
contracts and own resource closure. The worker host stops admission and joins
active calls before closing dependent resources.

| Package under `internal/` unless otherwise shown | Responsibility |
| --- | --- |
| `api/handlers/{rest,a2a}` | Translate transport types into application operations |
| `api/services/executions` | Submission, status, cancellation and detail presentation |
| `api/services/catalog` | Configured repository/workflow listing, ordering and pagination |
| `api/adapters/temporal` | Implement the application `Engine` interface: start, observe, cancel and health |
| `api/repositories/executions` | Atomic plan/execution persistence and execution/detail reads |
| `api/repositories/events` | Ingestion, checkpoints, event publication and projections |
| `api/database` | Connections, schema checks and migrations |
| `workflows/{catalog,definition,plans,executions,orchestrator}` | Resolve configuration, validate definitions, model accepted work and interpret the graph |
| `workflows/steps` | Typed step contracts, bindings and registration |
| `agent/config` | Agent setting validation/resolution without importing the executor or native harnesses |
| `api/auth` | Shared bearer protocol and credential setting names, without importing the server |
| `worker` | Temporal admission, activity context and shutdown |
| `pkg/{git,github,process,rsync}` | Generic Git commands, GitHub URL/SHA values, process execution and file transfer |

Repositories borrow the caller-owned pool; they do not close it. Services use
behavioral interfaces rather than Temporal SDK client types. The API root
composes handlers, middleware and the embedded dashboard.

## Workflow, plan and execution

A **workflow** is a reusable definition of inputs, steps and routes. A **plan**
records submitted intent. An **execution** runs a frozen resolved snapshot and
records its result; multiple executions may reference a plan.

The API validates the requested repository/workflow and inputs, then saves the
plan and execution atomically before starting Temporal. Catalog resolution
injects the repository URL/base branch only through declared inputs. Registered
step contracts validate bindings, typed values and outputs. Missing required
configuration and unknown inputs fail explicitly. Configuration edits affect new
submissions; accepted executions keep their snapshot.

See the [workflow contract](workflow-contract.md) and the
[software-change template](../config/workflow-templates/software-change.yaml).

## Steps, activities and agents

A **step** is a configured graph node; a **step type** owns its input/result
types, validation, executor, activity registration and observation metadata.
An **activity** performs one independently retried effect. Workflow `type`
selects that contract; `id` identifies one configured instance. Agent step modules live under
`internal/workflows/steps/agent/{implement,review,report}` and own their prompt
construction, response schema, and answer acceptance.

Steps compose through typed bindings: review feedback or CI diagnostics can
satisfy an implementation input, while candidate references carry an exact committed SHA.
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

A workspace has identity `(execution_id, group, name)`. Steps selecting the same
name share tracked/untracked files across visits; different names select separate
checkouts. Metadata, native homes and recovery receipts stay outside checkouts.

Each workspace step reserves one business worker through a short-lived Temporal
session. The manager restores that execution/group before business work, saves
it afterward (including after terminal business failure), then cleans the worker
only after Save succeeds. One session per worker makes the lifecycle exclusive;
other workers can run concurrently and the next step can use another replica.
GitHub steps use ordinary queue dispatch.

`cmd/workspace-manager` composes `internal/workspacemanager` and `pkg/rsync` with
persistent storage. It performs transfers, while Temporal assigns business work.
`cmd/workspace-transfer` runs as a restricted SSH forced command beside each
worker, sharing that worker's working volume and filesystem lock.

Each configured step schedules one business activity. For the shipped graph:

```mermaid
sequenceDiagram
  participant W as Workflow
  participant D as Assigned development worker
  participant G as GitHub worker
  Note over W,D: Each workspace step gets its own session; worker assignment may change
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

Workflows may omit publication, add checks, or explicitly prepare a clean named directory from
an exact local commit. Local clean preparation excludes dirty/untracked source
changes and requires no push. A new prepare visit authorizes destination
refresh; a retry of an old prepare never resets later work.

Every workspace activity holds a lease and joins its native process tree before
releasing it. Accepted answers and completed receipts reconcile lost replies
without another agent invocation. Commit intents and push reconciliation belong
to their explicit steps. An unchanged commit reuses HEAD; unexpected remote
movement fails without force push.

Fresh agent mode deletes its temporary home. Resume mode retains an exact native
ID and home per execution/workspace/step/effective runtime. Different steps keep
separate conversations even when they select the same agent and workspace. After
unfinished work, retry the same task/feedback against preserved files and
configured native history. Retries add no custom recovery prompt or turn journal.

The manager retains the latest complete saved state after every execution
outcome. It stages replacements using unchanged current files as an rsync basis,
publishes atomically, then retires old payloads. Save/Cleanup retries do not rerun
business work. Missing established state fails explicitly.

| Mechanism | What repeats | State used |
| --- | --- | --- |
| Activity retry | One failed business activity in the same visit | Current working files |
| Session recovery | Interrupted step, up to three session attempts in the same visit | Latest complete manager save; unsaved work can be lost |
| Manager retry | Setup, Save or Cleanup transfer | Transfer state and durable receipts |
| Pending poll | Inspection after a durable timer, in the same visit | Same configured inputs |
| Graph revision | A new visit selected by a route | Prior step exports and saved workspace |

Once Save is confirmed, losing the worker during Cleanup never repeats business
work. Scheduled retention and workspace archive downloads remain future work.
For publication, cancellation, reset and backup details, see
[storage and recovery](operations/storage-and-recovery.md).

## Events and presentation

Worker capture sends immutable originals through an outbox to the API.
`internal/events/temporal` collects workflow/activity observations and
interprets direct step activities through registered metadata. Native Temporal
session management remains raw infrastructure history and creates no business
visits. This collector is separate from the command adapter under
`internal/api/adapters/temporal`. Workspace visits complete after manager Save succeeds; explicit Git steps remain
separate visits. The backend read model
does not control execution outcomes.

Captured originals and normalized observations update a persisted application
read model. The browser receives that state and agent output through one SSE
connection; engine correlation stays internal. See [execution state and
output](events.md) for visit identities, capture status, cursor behavior and
occurrence ordering.

Delivery uses HTTP and PostgreSQL with a private worker outbox. The API owns central ingestion.
Provider transforms retain immutable source bytes separately from interpreted
records so normalization can be corrected without losing original evidence.
`internal/api/repositories/events` commits selected generations, normalized events
and projections atomically, and commits collected originals with their checkpoints.
It shares a locked publication counter with the executions repository, preserving
commit order. Identity/correlation normalization belongs to `internal/events`,
independently of SQL. The
[parser evaluation](research/2026-10-21-agentexec-review.md) records why a
previously considered dependency was not adopted.

Claude stdout is captured through an invocation-owned temporary file, tailed
into the existing log/capture writers while the process runs. This prevents
nonblocking CLI output bursts from being truncated by pipe backpressure at exit.
The file is removed after output drains. A missing terminal result remains an
activity error; narrative output is never substituted for a structured decision.

## Release identity

For main changes that require a build, CI runs the required checks, creates a
`v0.<build>.0` Git tag on the exact source commit, then builds and publishes the
application and workspace-transfer images using that version and revision. PR
builds retain `dev-pr-<number>-<sha>` versions and do not create release tags.
A tag identifies the source selected for a release; it can exist before image
publication finishes or if publication fails. Check the image job before deploying.
Reruns reuse the tag only when it still points at the same commit.

CLI installation and embedded version behavior are documented in
[README](../README.md#install-with-homebrew).

## Verification

See [development and verification](development.md) for local commands, test
placement, the isolated mock stack and CI resource settings.
