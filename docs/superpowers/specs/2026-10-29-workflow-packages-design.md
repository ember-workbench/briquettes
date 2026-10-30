# Cohesive workflow packages and execution terminology

Status: approved; implementation in progress.

## Intent and decisions from the discussion

Make workflow behavior discoverable through cohesive Go packages. A maintainer
should be able to understand a step's contract and behavior without tracing
role-specific switches through shared prompt, dispatch, validation, and execution
code. Workflows compose compatible step outputs and inputs explicitly.

Keep the name `orchestrator`. Keep the existing API, orchestrator, and worker
process split. Use packages within the existing Go module. Add no unrelated
renames or new product capabilities.

Put plans and executions under `internal/workflows`. The user explicitly asked
to replace application “run” terminology with “execution” throughout the product
and implementation. Use `events` for collection, processing, storage and querying
of events from Temporal, agents and workers. Keep Temporal-specific concepts
explicitly named; do not introduce generic scheduler/provider terminology merely
to hide the intentional Temporal dependency.

Task title and description are explicit inputs of the agent-based steps that
need them; they are not requirements of the agent runtime. Each owning step
validates those inputs and renders its prompt. `agentinvocation` accepts the
assembled prompt, response schema and acceptance callback, and owns heartbeat
and capture for that call. It owns no task DTO, checkout policy, receipt store,
or report publisher. Those dependencies are declared by their step consumers.
Tests live with the contract, activity or orchestration they verify; do not
introduce catch-all contract-test or agent-activity-test packages or fixture
adapters that recreate the retired role dispatcher.

## Terminology

- Workflow: the reusable process definition.
- Step: a configured operation within a workflow.
- Plan: the selected workflow, repository and supplied inputs.
- Execution: one application execution of a plan.
- Activity: a Temporal activity used to perform work.
- Event: something that happened, carrying its source and execution context.

Events are not limited to Temporal. Temporal lifecycle events, agent output/tool
events and worker events use the same collection and querying responsibility.
Captured source records and normalized events remain distinct storage concepts;
neither is another application execution. Avoid using “history” as a separate
domain concept or package name for this responsibility.

First establish package ownership while preserving current activity composition.
Splitting checkout, agent execution, commit, and push into separately configurable
workflow steps is deferred.

Backward compatibility is explicitly not a requirement. Do not add legacy wire
aliases, old snapshot decoders, dual read/write formats, compatibility wrappers,
or fallback branches for superseded behavior. Target one clean current contract.
Handle any required stored-data transition once at migration/cutover, not through
permanent special cases in application code. Keeping old application records
readable is not an acceptance requirement.

## Approaches and recommendation

1. Move existing packages without redistributing responsibilities. This preserves
   scattered knowledge and does not meet the stated goal.
2. Organize by workflow responsibility, give concrete steps cohesive packages,
   and separate process-specific adapters where actual dependencies require it.
   This follows the package direction agreed in the discussion and is recommended.
3. Restructure packages and redesign activity composition together. This changes
   both ownership and execution semantics, making recovery regressions harder to
   isolate. Defer that second design discussion.

The exact subpackage layout and interfaces below are proposed design details,
not prior user decisions.

## Package structure

```text
internal/
  workflows/
    definition/           # Graph, policy, binding declarations, validation
    catalog/              # Factory/templates, repository associations, resolution
    plans/                # Saved workflow selection and user inputs
    executions/           # Frozen snapshot, saved execution, progress/results
    orchestrator/         # Temporal graph execution and step executor registry
    agentinvocation/      # Agent call observation and heartbeat inside Temporal activities
    steps/                # Shared contract/value interfaces, invocation/result envelope
      implement/
      review/
      report/
      githubci/
      githubpr/
      codevisit/          # Shared code visit sequence, Git activities and wire contracts
      internal/
        scheduling/       # Temporal scheduling options and result decoding
  agent/                  # Agent invocation independent of workflows/Temporal
    config/               # Independently importable settings, validation and resolution
  harness/                # Codex, Claude, mock CLI adapters
  workspace/              # Private visit identity, paths and leases
  artifact/               # Immutable outputs and receipts
  api/                    # HTTP/A2A translation and wire mapping
    auth/                 # Shared bearer credential protocol/configuration names
    executions/           # API-side submit/status/cancel, queries and presentation
    database/             # Shared pool setup, schema checks, all application SQL
      migrations/         # Migration briquettes and schema version requirements
  factoryclient/
  dashboard/
  events/                 # Types, validation, ingestion, processing and queries
    temporal/             # Temporal event collection/interpretation
    transport/            # Shared generated-wire conversion used by API and client
  capture/                # Agent/worker capture, durable outbox and delivery
  worker/                 # Temporal activity hosting, admission and shutdown
  logging/
  temporalconfig/

pkg/
  git/                    # Standalone Git mechanics; no Briquettes/internal imports
  github/                 # GitHub repository URL/name and commit SHA validation
  process/                # Context-bound subprocess-group execution
  factoryapi/             # Existing generated HTTP types/client
```

This is the package-level target, excluding tests/assets/generated
subdirectories. The shared code-visit package implements phase composition and
publication; it is not an additional configurable YAML step type. Existing `cmd` roles and generated `pkg/factoryapi` remain.
All application-owned identifiers containing “run” are audited for the rename;
SDK methods such as `Run`, GitHub workflow runs, and Temporal run IDs keep their
external meaning and spelling where required by those APIs.

Concrete step packages own their public input/result types, outcome constants,
contract, input construction, workflow-side execution, activity implementation,
and any prompt, answer schema and answer validation. Start with files such as
`contract.go`, `activity.go` and `prompt.go` in the same package. Do not add an
`activity/` subpackage preemptively to isolate imports. Importing a step must not
construct worker dependencies, start processes or require credentials; executable
composition roots construct the dependencies that their process actually uses.

### Standalone supporting code

Extract genuinely reusable mechanics into `pkg`, not entire Briquettes integration
packages. `pkg/git` owns Git command execution and the Git operations actually
needed by existing callers, object-ID/ref validation, and Git-level errors. It
takes explicit repository paths, environment/configuration and author settings;
it imports no Briquettes `internal` package. Do not carry Factory author defaults,
GitHub-only URL restrictions, Conventional Commit policy, visit layout, recovery
receipts, candidate publication or Temporal errors into this public package.

`pkg/process` supplies the existing context-bound process-group lifetime behavior,
used by both the Git implementation and harness. Preserve supported platforms,
cancellation classification, pipe draining and descendant cleanup. Move the
existing implementation/tests rather than designing a process framework.

`workflows/steps/codevisit` owns the factory-specific published candidate contract,
checkout, recovery, commit/push publication and the Temporal phase adapters.
`internal/gitops` is removed. Generic commands live in `pkg/git`; independent
GitHub URL/name and exact-SHA rules live in `pkg/github`. Commit message
construction from summary/review feedback belongs with the publishing step and
its shared code-visit component. No workflow candidate types belong in `pkg/git`.

Assess other helpers by the same criterion; do not promote artifact, workspace,
capture or agent packages solely because multiple internal callers use them.

Group cohesive behavior first, then make runtime ownership explicit. A package
can serve several processes without splitting its behavior between those process
directories. Requiring storage through a consumer-owned interface does not give
the package ownership of the database connection or SQL implementation.

## Contracts and composition

The shared `steps` package is a small protocol package, not a collection of
domain implementations. It defines contract metadata, binding value-kind
interfaces, invocation identity, and the common outcome/export result envelope.
It must not import concrete steps, workflow definitions, persistence, harnesses,
or Temporal worker code.

Each concrete step supplies its own descriptor, typed input construction and
result validation. Value kinds have owning validators and stable compatibility
identities; candidate validation remains owned by Git and check validation by CI.
The shared package does not contain switches listing those domain kinds.
CI check value types/validators live in the CI step package. Step contracts may reuse these
domain value types without depending on another step's executor. Implementation
does not import review/CI to interpret the origin of candidate or feedback values.

The orchestrator defines the narrow workflow-side executor interface. Each
concrete step implements it. The interface receives a Temporal workflow context,
the resolved invocation/input, worker routing, and execution policy; it returns
the common step result. No external I/O occurs in workflow-side execution.

Registries are assembled at executable composition roots and passed to consumers.
Definition validation consumes descriptions, not concrete steps. The catalog
owns selecting and resolving definitions; HTTP handlers do not assemble contracts
or interpret step rules. `cmd/api` may wire descriptors through the catalog's
constructor without giving the transport layer concrete-step knowledge.

Keep existing configuration operation names and selectors: `agent.run` with
literal `result_contract` values `implementation`, `review`, or `report`, plus
`github.ci.inspect` and `github.pr.create`. Explicit registry entries resolve
these existing selectors to concrete step descriptors/executors. Shared code
must not switch on agent role, result-contract name, or concrete input type.
Unknown and duplicate registrations fail explicitly.

### Typed contracts and explicit configuration

Each step owns typed configuration, input and result models. Descriptor metadata
declares required/optional fields, supported value kinds, outcomes and capability
requirements. Strict decoding rejects unknown fields, null/wrong shapes and
trailing values. Explicit presence validation distinguishes a missing value from
a Go zero value; semantic validation checks nonblank and cross-field requirements.
Neither Go types nor the agent JSON schema alone enforce this entire contract.

At workflow load time validate step selection, configuration, required bindings,
literal values, compatible outputs/inputs, routes, polling and required worker
capabilities. At execution time bind into the owning typed input and validate
resolved values before side effects. Invalid configuration/input is a clear
nonretryable contract error; operational failures retain their existing retry
classification. Tests check descriptor/schema/Go model consistency.

Step contracts and agent response contracts are distinct. The step owns both:
for example, review's agent returns assessment/feedback/decision/title, while its
completed step also exports the candidate produced by mechanical publication.
An agent-backed activity receives the reusable agent executor as a dependency,
constructs its own prompt/schema, invokes it and validates/accepts its answer.
The agent executor never receives a step object or selects a role/schema.

Keep YAML selection syntax without preserving hidden behavior: registry selection
chooses the owner; that owner explicitly defines execution effects. Any setting
needed to determine business behavior must be supplied or declared in its owning
contract. Do not infer effects from an agent answer schema or silently synthesize
business configuration. Declared operational defaults may remain named, documented
defaults; do not remove legitimate explicit workflow defaults or overrides.

Specifically require the effective `on_limit` destination from workflow defaults
or the step; remove the implicit `end:changes_requested`. Polling uses an outcome
declared by the selected step and cannot also route that same outcome. No shared
validator may require CI's literal `pending`. Workspace/agent-setting eligibility
and instruction override validation/application come from the selected owner's
typed contract, not checks for `agent.run`. The catalog delegates those rules
while retaining shared model/tool setting resolution in `agent/config`.

Generic binding handling owns references, defaults, availability and compatibility.
It does not construct concrete agent messages. Each step constructs and validates
its own input after bindings resolve. The workflow owns edges, binding selections,
polling policy, and routing outcomes.

For review → implementation, bind the reviewed/published candidate and feedback
to implementation inputs. For CI → implementation, bind the inspected candidate
and CI feedback to the same compatible inputs. Implementation must not know which
step produced those values. Preserve named-step versus incoming-value semantics
and rejection of missing, incompatible or undeclared fields.

Workflow inputs continue to be enforced by workflow resolution: undeclared names,
required/nonblank values, declared defaults, allowed types, and the existing
16 KiB per-input bound. Keep the 64 KiB step-result bound and 1 MiB frozen-snapshot
bound. Put named constants with their owners; do not silently change limits.

## Prompts and existing behavior

Remove review/implementation/report branching from the shared agent package.
Each agent step owns the complete instructions for its response contract and its
domain context. Shared invocation receives an already constructed prompt, schema,
working directory, resolved settings and invocation observer. Harness/provider adapters
remain responsible for CLI mechanics rather than workflow roles. The mock harness
must also stop selecting business behavior from production role constants; use
explicit fixture/adaptor injection to preserve existing mock scenarios.

Implementation and review retain checkout → agent → commit → push, independent
phase retries, and current exported candidate semantics. Their common mechanical
sequence may be private shared code under the steps tree if needed; it may not
switch on the caller's role or become a new public configurable step.

Review still requires a candidate; CI is optional, but supplied checks must have
passed for that candidate SHA. Both review decisions still publish, including an
empty commit for no edits. Report still needs no Git checkout and returns a stored
report artifact. PR creation still reconciles a matching existing open PR. CI still
inspects the exact SHA and returns pending/passed/failed without dispatching CI.

Preserve private workspace ownership, new-visit versus retry identity, accepted
answer receipts, commit intent/pinning, lost-reply recovery, cancellation, error
classification, bounded I/O, explicit logging identity and replay-safe workflow
logging. These invariants are not optional consequences of moving code.

## Lifecycle and resource ownership

Package placement must follow ownership as well as subject matter. Merely placing
`agent` outside `workflows` does not make it reusable if it imports step identity,
Temporal activity APIs, or requires a workflow execution to invoke a model.
The shared agent core must not import `workflows` or Temporal. Workflow activity
adapters supply context, working directory, resolved agent settings, prompt,
schema and observers. Other callers can supply those directly; no additional
agent hosting mode or long-lived conversational agent is being built here.

| Lifetime | Owner | Resources and termination |
| --- | --- | --- |
| API process | `cmd/api` | DB pool, Temporal client, HTTP server and event collector/processor goroutines; stop dependents before closing clients/pool. |
| Worker process | `cmd/worker`, with hosting delegated to `worker` | Construct shared clients, workspace manager, capture outbox/sender and supplied activity registrations; the host rejects new work, stops polling and cancels/joins admitted activities before the composition root stops sender and closes outbox/clients. |
| Orchestrator process | `cmd/orchestrator` | Temporal workflow worker/client; stopping the process does not delete or complete durable application executions. |
| Plan | `workflows/plans` and repository | Persisted intent; it is not a request context, process or running session. |
| Application execution | `workflows/executions` and orchestrator | Frozen inputs, durable graph progress and terminal outcome; outlives submit requests and service restarts. |
| Step visit | Owning step, addressed by orchestrator | One graph entry; workspace files, accepted answer and Git recovery records survive retries. A later visit gets a new identity/workspace. |
| Activity attempt | Step activity adapter | Cancellation, heartbeat, exclusive workspace lease and transient I/O; retries retain logical visit identity but not live resources. |
| Agent invocation/session | `agent`, implemented through `harness` | One fresh CLI conversation/process tree and temporary session home; stop/join subprocesses and drain output before removing temporary state or releasing the caller's workspace lease. |
| Capture session | `capture`, connected by activity adapter | Records one invocation's output and acceptance; ends independently of later commit/push. Durable queued event data can outlive the session and worker. |
| Events, artifacts and receipts | Their durable storage owners | Survive request/session/attempt completion; retention or deletion is separate from closing a handle or completing an execution. |

Agent executor/harness instances and resolved configuration can be reused by
multiple invocations; they are not themselves running agent sessions. Do not put
mutable per-invocation state on a shared instance. Configuration snapshots remain
fixed for an accepted execution; reading current process configuration on retry
must not silently change that execution's agent settings.

The step activity owns accepted-answer validation and durable acceptance. It may
ask the shared invocation path to run a supplied acceptance callback so capture
can record the result; the agent core must not know the callback's business rules
or receipt format. A retry that finds an accepted answer skips invoking the agent.
Commit/push retries must not create another session or repeat accepted model work.
Record response receipt, acceptance and eventual step completion as distinct
events; process exit alone does not mean an answer is valid or the step completed.

Construct Temporal/execution correlation and schedule heartbeats in the workflow
activity adapter, not in the reusable agent core. Supply an invocation observer
to associate output with events. This does not require weakening event ingestion's
workflow execution identity validation or inventing optional IDs throughout it.
Shared agent invocation can be used without the workflow-specific event adapter.

Contexts follow these lifetimes: submitting HTTP request cancellation stops the
submission call, not an already accepted durable execution; explicit cancellation
targets that execution. Activity cancellation stops all child processes and
joins writers before releasing a lease. Capture finalization may use its existing
bounded cleanup context after cancellation; it may not create unbounded detached
work. Keep the existing startup capture failure and later telemetry degradation
semantics, so event delivery failures do not rerun accepted model work.

An outbox entry is removed only after delivery acknowledgement; shutdown does not
discard pending entries. Closing a capture session or workspace lease does not
delete durable records/workspaces. This refactor adds no automatic workspace,
artifact or event garbage collection and no new retention policy.

## Worker hosting

Extract the cohesive hosting behavior currently in `cmd/worker/lifecycle.go` and
common registration wrappers into `internal/worker`. Start with `lifecycle.go`
for startup/shutdown and active-call tracking, `registration.go` for registering
supplied activity capabilities, and `activity.go` for common lifecycle/logging
wrappers. These are files in one package, not separate frameworks or subsystems.

The worker host owns polling the configured Temporal activity queue, admitting
and tracking calls, propagating process-shutdown cancellation, rejecting new
calls during shutdown, stopping polling, and joining all admitted work before
returning. Preserve existing activity errors, contexts and Temporal retry
classification through wrappers.

`cmd/worker` reads deployment configuration, constructs concrete clients and
dependencies, assembles advertised activity registrations, starts the host and
capture delivery, and closes process resources in dependency order. It supplies
step activity implementations and shared Git activities; `worker` does not
switch on implementation/review/report/CI/PR types or construct their dependencies.

Step packages own activity behavior, contracts, prompts and domain validation.
Shared agent/Git/workspace packages own their capabilities. The host owns none
of answer acceptance, workspace recovery, Git publication or event persistence.
Its interface stays limited to configured hosting and supplied registrations;
do not add dynamic plugins or a general worker framework.

## Plans, executions, and process boundaries

`plans.Plan` owns selected workflow/repository identity and supplied inputs.
`executions` owns the immutable resolved snapshot, saved submission facts,
execution progress and result. Move shared step invocation/results out of the
old `execution` package into `workflows/steps`, avoiding a cycle between graph
definitions, executions, and step implementations.

`api/executions` owns submission acceptance, same-ID retries, status and
cancellation, including Temporal start/query/cancel integration. It depends on
consumer-owned narrow persistence and Temporal client interfaces where testing
needs substitution. Do not invent a generic scheduler backend or plugin layer.
Shared workflow execution models do not import API services or their Temporal
integration. API execution services import the shared models, not vice versa.

The API executable opens the application DB, constructs repositories/services,
and serves transport adapters. The orchestrator receives a frozen execution;
it imports neither API services nor application database code. Workers register only
advertised activity capabilities and have no application DB connection.

`cmd/migrate` applies migrations. The API checks schema compatibility; it does
not auto-migrate. The DB-backed maintenance command `cmd/history-reprocess` becomes
`cmd/events-reprocess` as part of adopting the agreed events terminology; its
reprocessing role and behavior remain unchanged.
Keep `cmd/orchestrator`, `cmd/worker`, `cmd/api`, `cmd/submit`, and their roles.
The “worker runs one activity” or SDK `Run` vocabulary is not an application
execution entity and does not justify unrelated command renames.

## Persistence and events

Keep event behavior cohesive while making process-specific infrastructure
ownership clear. Reusable event behavior stays under `events`; the API owns
database access and supplies it when hosting event services. This is package
organization, not a move to additional processes or databases.

Keep one application database and pool owned by the API service. `api/database`
owns connection setup, schema checks, plan/execution/event SQL and transactions.
Organize its files by responsibility (`plans.go`, `executions.go`, `events.go`,
`collection.go`, `processing.go`, `queries.go`), keeping consumer interfaces narrow.
Do not split the same database's access into workflow and event persistence trees.
The API execution service chooses when to atomically save a plan and execution;
the database package owns the SQL transaction. Preserve concurrent duplicate handling and confirmation after
Temporal start, including lost-response recovery and plan identity matching.

`api/database/migrations` owns migration execution and schema requirements.
Checked-in ordered SQL stays in `db/migrations`; applied SQL remains immutable.
Both `cmd/migrate` and the API schema check use this API-owned migration package.
Remove the overlapping top-level `database` and `migrations` Go packages after
moving their responsibilities. The maintenance command uses the same database
package; this does not make the orchestrator or workers database clients.

`events` owns event/source-record types, correlation identity, validation,
ingestion, processing, normalization, projections and query services. Persistence
interfaces are narrow and defined by their consumers in this package. API and
worker/client code can use it without importing API services or database code.
`events/transport` only translates those types to/from generated HTTP wire types;
it owns no server lifecycle, ingestion loop, processing loop or database access.
`capture` owns agent/worker-side observation, durable buffering and delivery.

`events/temporal` owns Temporal collection/interpretation. `cmd/api` starts/stops
event services and supplies implementations from `api/database`. Worker-side
capture sends events through the API; workers never import `api/database`.
Reusable agent invocation uses an observer rather than importing these API
services. Do not split event behavior into `api/events`: API runtime ownership
does not require scattering the event responsibility between packages.

### Event pattern and step independence

Use event records plus source adapters and explicit projections, not a central
switchboard that recognizes every step. Source-specific adapters remain beneath
the cohesive events directory where they own real source behavior. This does
not introduce an event bus, subscription framework or separate event service.

The event envelope owns source, correlation, time, payload and record identity;
it does not infer review/implementation meaning from field names. Temporal source
decoding can use the SDK converter to read the shared invocation envelope and
preserve activity input/result JSON. Do not recreate `schedulerhistory/payloads.go`
with concrete activity-type switches. Only when meaningful interpretation needs a
typed decoder should its owning step/Git integration supply that decoder through
composition-root registration; do not build a codec framework preemptively.
Unknown source types cannot silently be treated as valid concrete step inputs.

Activity/phase metadata and mapping from a physical activity to a logical step
visit belong to their owners. Event collection and API presentation consume that
explicit information rather than reconstructing checkout/commit/push identities
or enumerating agent activity names. Preserve correlation across mechanical phases.

Application execution models/list filters/progress/results belong to
`workflows/executions`, not a renamed `events.Run` model. API execution query
coordination composes execution facts with event observations. Source-specific
normalization remains in event adapters; execution lifecycle projections and
step-completion rules belong with executions and declared step metadata. Preserve
atomic event/projection writes in `api/database` when moving these responsibilities.
Allow responsibility-based subpackages when that improves cohesion; do not split
the same event behavior merely by which executable calls it.

Remove `api/run_presentation.go`'s business heuristics rather than moving them:
agent activity-name lists, special `agent.run` filters, recognition of
`summary`/`commit_title`/`feedback` as completion proof, and treating accepted or
exited agent sessions as completed steps. Use explicit authoritative completion
evidence. An agent phase finishing is not publication finishing; commit/push
running or failing must remain visible. Add a test that covers this distinction
during a multi-phase step, not only after the whole execution has finished.

Do not split plan/execution creation across independently committed repositories.
Do not introduce a generic repository framework, DB per package, automatic
dispatcher/outbox, or new plan editing/re-execution capabilities.

Separate execution submission facts from event-derived observations without
breaking transactional projection updates. Inventory the existing shared event
cursor and collection checkpoint updates first. Transactions updating collected
events and execution projections must stay in a single cohesive database
operation. Helpers within `api/database` reuse the same transaction rather than
opening a second one or exposing transactions to application services.
Keep one owner for each SQL operation and named parameter validation.

## Rename and obsolete-code cleanup

Change application routes `/api/runs` to `/api/executions`, generated names,
`run_id` identity fields to `execution_id`, API/A2A messages, CLI options/help,
dashboard labels/routes, logging keys, tests, fixtures, and current documentation
together. Keep application execution identity distinct from Temporal identifiers.
Do not use a blind textual replacement.

There is an existing naming collision: the current `history.Correlation.ExecutionID` and the
database `executions` table currently identify collected scheduler executions,
while `RunID`/`runs` identify the application entity. Use
`execution_id`/`executions` for the application entity and
`temporal_execution_id`/`temporal_executions` for the existing collected Temporal
entity. The latter is a correlation identity derived from the Temporal namespace,
Workflow ID and Run ID, not an event ID or the raw Temporal Run ID. Each source
record and normalized event has its own separate ID. Keep the raw Temporal Run ID
explicit in Temporal-specific context; external SDK/wire field names remain as
required by Temporal. Rename all related
foreign keys, joins and projection fields consistently. Never collapse these
identities or introduce duplicate JSON keys. Do not redesign or add identity
mechanisms as part of this package refactor.

Move existing `history` types, validation, ingestion, processing and queries
together to `events`, shared wire conversion to `events/transport`, SQL to
`api/database`, and `schedulerhistory` to `events/temporal`. Update
application-owned package/type names, event endpoints and clients, commands,
dashboard text, tests and current documentation consistently. Retain Temporal's
own term “workflow history” when referring to its external API; that does not
name the application's multi-source event subsystem.

Rename application database tables/columns/indexes/constraints using the next
ordered up/down migration. Keep the resulting schema and relationships consistent. Existing
migrations are immutable and remain with their historical names. Historical
design/verification notes and exact retained provider records are not rewritten.

Rollout is a coordinated breaking upgrade of binaries, contracts/configuration
and schema. The user has no workflows running and explicitly deferred stale
worker queue cleanup unless it becomes a real problem. Do not add an outbox
migration, queue-drain/reset tooling, old HTTP routes, wire aliases, old-shape
decoding or replay compatibility for this refactor. Normal current-format queue
durability remains required; old-format retention is not. Keep schema changes
in ordered migrations. This document executes no data deletion or migration.

Remove `repositoryworkflow`, `workflowpath`, and obsolete `instruction_files`
execution support. Current templates already require inline instructions.
Replace fixtures that read `.midnight` files with current templates. Delete old
decoding and execution support rather than retaining compatibility shims. No new
repository file convention is introduced.

## Coupling and deletion checklist

The following existing sources must be redistributed or deleted, not merely
renamed. This audit is based on the current source at `34524d9`.

| Existing source | Required disposition |
| --- | --- |
| `operations/contracts.go`, `bindings.go`, `values.go` | Owning typed descriptors/input construction/value validators; generic reference handling stays workflow-owned. No concrete-step switch in shared code. |
| `operations/results.go` | Review feedback requirements move to review; candidate/branch completion moves to publishing steps/helper; shared validation checks only declared contracts/envelopes. |
| `definition/policy.go`, `validate.go` | Explicit limit destinations and contract-driven polling, without review/CI literals. |
| `definition/workers.go`, `operations.go`, `agent_settings.go`, `catalog_load.go`, `catalog_resolve.go` | Owner-declared capabilities/configuration and overrides, not operation-name tests for agent settings, workspace requirements or instructions. |
| `agent/messages.go`, `prompt.go`, `response.go`, `schemas/*`, `implement.go`, `review.go`, `report.go`, `activity.go` | Move concrete DTOs, prompts, schemas, business validators, receipt coordination and Temporal/lease handling into step owners/helpers; retain only reusable agent mechanics. Remove superseded role-spanning contexts and selectors. |
| `harness/briquettes.go`, `mock.go` | Remove production role constants, `ResultContract` and mock-only visit/`Round` dispatch. Supply current test/demo scenarios explicitly, not through business switches in shared harness code. |
| `schedulerhistory/payloads.go`, `transform.go` | Generic current-contract payload capture plus owner-supplied metadata where needed; no lists of agent/CI/PR types or hardcoded publication phase reconstruction. |
| `api/run_presentation.go`, dashboard agent/output presentation | Use declared activity/phase/completion evidence; remove old answer-shape fallbacks such as `commit_message` when no longer in the supported contract. |
| `history/record.go`, `queries.go`, `repositories.go` | Separate application execution models/queries from event observations; preserve combined transactions and API query composition. |
| `artifact/receipt.go`, `store.go`; `workspace/identity.go`, `manager.go`, `phases.go` | Do not move imports wholesale from `execution` to the frozen-execution/catalog package. Keep invocation/phase rules workflow-owned; pass explicit scope/identity to storage helpers and retain lease/digest/recovery invariants. Audit dependency direction before finalizing signatures. |
| `definition/execution.go` | Remove obsolete repository-source `Repository`, `BaseBranch`, `Commit` fields. Keep current configuration provenance and template identity. |
| `InputDeclaration.DefaultFrom` and computed-default branches | Remove unsupported `default_from` configuration, which is currently always rejected, rather than carrying an unused feature forward. Strict decoding rejects it normally. |
| Instruction-file fixtures/helpers and repository-loader tests | Replace with current deployment-owned templates and inline instructions; delete tests of removed behavior. |

Delete old packages once their responsibilities have moved: `operations`,
`definition`, `execution`, `orchestrator`, `githubci`, `githubpr`, `history`
(including its persistence package), `schedulerhistory`, `database`, `migrations`,
`repositoryworkflow`, `workflowpath` and `internal/process`. Keep the target
packages, not forwarding aliases, compatibility wrappers or duplicate exports.
Keep `agent` and `harness` with the responsibilities above; remove `gitops` after
consolidating its workflow-specific behavior into codevisit.

The acceptance audit must examine production code, tests, fixtures, demo/replay
tooling, generated clients, scripts and current documentation. Historical design
records and immutable migrations are not dead application code to rewrite.

## Verification and acceptance

- Each concrete step has contract and behavior tests through its public interface.
- Generic agent invocation accepts a supplied prompt/schema with no knowledge of
  implementation/review/report; exact response fields/outcomes remain covered.
- Definition tests cover unknown steps, duplicate registration, missing required
  fields, incompatible bindings, unknown outputs, and missing outcome routes.
- Typed contract tests cover unknown/null/trailing values, missing versus zero
  fields and cross-field semantics; load-time and runtime validation are distinct.
  A synthetic additional step must work through registration without editing
  shared prompt, binding, result, event decoding or dispatch switches.
- Policy tests cover non-review terminal outcomes and a non-CI polling outcome;
  missing effective `on_limit` fails validation instead of assuming review.
- Execution tests exercise review → implementation and CI → implementation and
  retain phase retry, cancellation, accepted-answer and commit/push recovery tests.
- Lifecycle tests prove fresh agent sessions on retries without accepted answers,
  no invocation after durable acceptance, stop/join before lease release, worker
  shutdown ordering, and durable pending outbox entries across restarts. Preserve
  the distinction between response acceptance and full step completion.
- Worker-host tests cover start failure, shutdown admission rejection, cancellation
  of active calls and joining cleanup before dependent resources close. Exercise
  supplied registrations without business-type switches in the host.
- Submission tests preserve atomic plan/execution creation, duplicate races,
  uncertain Temporal start recovery, and plan-identity conflict rejection.
- Migration tests cover fresh install, the documented breaking upgrade with
  existing data, down/up schema behavior, cursors and projection consistency.
  Do not add compatibility tests or runtime decoders for obsolete record formats.
- Wire tests assert new literal paths/fields across REST, A2A, client and dashboard;
  Temporal IDs and event IDs retain their distinct meanings. Generate transport code
  from the updated OpenAPI source; do not edit generated output.
- Check imports: API transport has no concrete-step knowledge; orchestrator and
  worker entry-point dependency graphs contain no API service or database packages.
  The reusable agent core imports neither workflow packages nor Temporal.
  The event package and transport import no API service or database implementation.
  `pkg/git` and `pkg/process` import no Briquettes `internal` packages. Check that the
  retired packages and symbols above have no active imports/callers; do not leave
  business constants/selectors in shared code under new names.
- Run the repository's frontend, generation, Go test/race/vet and isolated mock
  integration/replay checks. Record results only when actually executed.

Implementation should be delivered in reviewable stages: package contracts and
step ownership, workflow/catalog organization, worker-host extraction, API-side plan/execution ownership
and persistence, coordinated terminology/schema rollout, then obsolete-code removal
and final verification. Stage precise signatures and file moves in the implementation
plan after this design is approved.

## Completed code-visit boundary

`workflows/steps/codevisit` is accessible to executable composition roots and owns
published candidate identity, checkout/commit/push activity types and names,
preparation/publication recovery, receipts/leases, Temporal errors and the existing
four-phase sequence. Implementation/review reuse it; CI and PR consume its explicit
candidate value. Generic Git/process operations and independent GitHub identifiers
remain under `pkg`. There is no intermediate `gitops` package or forwarding alias.
