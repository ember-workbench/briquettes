# Shared workflow workspaces and retained agent conversations

Status: approved and implemented on `feat/shared-workspace-sessions`. Includes
subsequent approved amendments for reusable harness configurations, named agents,
per-activity native harness selection, and `workspace_group` naming. Configuration
and behavior are documented in the owning workflow and recovery guides.

## Intent

Let workflow authors orchestrate factory-defined workers, choose which steps
share files, and choose whether agent conversations continue across visits. Each
configured step maps to one business activity. Git preparation, commit and push
become explicit workflow operations.

The factory defines available capabilities and execution policy. The workflow
chooses how to compose them. A clean checkout should not require inventing
another worker type, and using another agent should not require copying the
repository.

Concrete YAML spellings and defaults labeled as proposals are design proposals.
Implementation and review are examples of the general capability, not special
cases in orchestration.

## Goals and boundaries

- Keep worker definitions in factory configuration: queues, supported
operations and storage group. Workers supply deployed execution environments,
credentials and operating-system permission boundaries.
- Define reusable harness configurations and named agents independently from
workers. Harnesses own native settings, MCP configuration and enabled tools;
agents select a harness, provider/model/effort and reusable instructions.
- Give workflow configuration explicit control over operations, routing, worker
selection, workspace selection and agent conversation reuse, within existing
factory validation and execution-policy limits.
- Pin workspace-using activities for one configured worker type to one worker
process per workflow execution, even when its queue has several identical
replicas.
- Allow several separately named directories on that selected process. Steps can
share one directory and later prepare a clean directory for another agent.
- Keep one configured step mapped to one business activity type. A step does not
expand into hidden checkout/agent/commit/push activities. Retries and configured
polling repeat that activity; Temporal session-management activities are
infrastructure rather than business steps.
- Preserve immutable invocation receipts, accepted-answer recovery, exact
candidate references, cancellation and separate visit/attempt history.
- Preserve the existing software-change example's configured CI-before-review
order. All other ordering, including any CI after review, remains the graph
author's choice.

This iteration does not add cross-worker workspace transfer, object-storage
recovery, an external sandbox service, parallel graph execution, reusable
subworkflow syntax, or new isolation between agents sharing a worker
environment. One worker may execute different native harnesses in successive
activities. It must not silently recreate lost work or claim exactly-once
execution of interrupted model turns.

## Change control

The initial deployment uses one `development` worker type for agent and local
Git operations, with the existing `github` worker kept separate for PR/CI.
Implementation and review remain workflow steps, not worker types. No security
profile framework is introduced. The later naming discussion selected
`workspace_group` for the worker's storage grouping and `group` in workspace
references, replacing the old owner terminology without aliases.

Before implementation, communicate any necessary departure that changes
behavior, public YAML, permissions, recovery or scope and obtain agreement. Do
not silently settle new product decisions while implementing. Routine internal
details remain within the approved contracts.

## Behavior before this feature branch

A step currently selects a factory worker. That worker supplies the queue, agent
defaults and `workspace_group`. Workspace identity also includes step ID and
visit, so assigning the same owner does not currently share a directory across
steps.

Implementation and review each expand into checkout, agent, commit and push
through `codevisit.Execute`. Each prepares its own checkout. Native agent homes
are fresh and deleted after invocation. GitHub PR and CI activities already use
repository/commit references without a directory.

The graph is serial, but activity retries can overlap surviving subprocesses
unless cancellation and ownership are enforced. Temporal affinity alone is
neither a filesystem lock nor a backup.

## Approaches considered

1. **Worker affinity with explicitly selected local workspaces — selected.**
Retain files on a selected process and let workflows group steps by directory.
Multiple directories can use one worker type and one pinned process. This avoids
normal-path repository transport while retaining clean-checkout boundaries.
Losing the selected process fails its session.
2. **One directory per worker type per execution.** Less workspace-selection
configuration, and enough for implementation/review sharing. It cannot express a
clean verification checkout on the same worker type while retaining the working
checkout. The discussion chose to support that practical case.
3. **Independent workers exchanging immutable artifacts, or an external
workspace service.** Useful for independent placement and recovery, but adds
transport or execution infrastructure. Deferred rather than required for
ordinary file sharing.

## Factory workers and workflow configuration

Keep factory worker routing, operation registration and `workspace_group`.
Worker definitions no longer contain an agent or select one native backend for
the process. Credentials remain deployed to workers. Factory-owned harness and
agent definitions supply the effective configuration for each agent activity;
the selected worker must be able to execute that harness. Do not introduce a new
worker profile or harness-admission policy in this change.

Proposal: workflows declare named workspaces, each referencing an existing
worker. A workspace step inherits that worker; an explicit `worker` must match.
This makes directory selection separate from worker capabilities without
duplicating capability definitions.

Abbreviated example, omitting ordinary bindings, policies and routes:

```yaml
workspaces:
  working:
    worker: development
  verification:
    worker: development

steps:
  - id: prepare
    type: workspace.prepare
    workspace: working

  - id: implement
    type: agent.implement
    agent: implementer
    workspace: working
    conversation: resume

  - id: commit
    type: git.commit
    workspace: working

  - id: prepare-verification
    type: workspace.prepare
    workspace: verification
    with:
      source_workspace: {value: working}
      candidate: {from: steps.commit.candidate}

  - id: verify
    type: agent.review
    agent: reviewer
    workspace: verification
    conversation: fresh

  - id: push
    type: git.push
    workspace: working

  - id: checks
    type: github.ci.inspect
    worker: github
```

This illustrates available operations, not a required sequence. A real graph
supplies its own routes and required bindings. It may return from verification
to the original directory, omit verification, or use a separately defined
security worker when different capabilities or permissions are needed.

Reject unknown workspace/worker names, conflicting worker selection, unsupported
operations, unknown agent/harness references, and agent or conversation settings
on non-agent steps. Freeze resolved workspace assignments, routing and effective
agent/harness settings in the accepted execution snapshot. A workspace-capable
operation must select an appropriate workspace in the new contract; unrelated
operations keep ordinary worker selection.

`workspace_group` remains the worker's storage grouping. Shared directory
identity becomes execution ID, group and workflow workspace name, independent of
step/visit. Within an execution, reject assigning the same storage group to
different worker definitions in a way that claims one local directory is shared
across independently placed processes. Native homes and invocation metadata
remain outside repository directories.

## Placement and directory lifetime

Create one Temporal Worker Session per configured worker type that is used by
workspace steps in an execution. All of that worker's workspace steps use its
session context, including steps selecting different directories. Do not create
a session per directory: that could place a clean verification directory on a
different replica.

For example, working and verification both select `development`, so both reside
on the same selected development-worker process. A workspace selecting another
worker definition uses a separate session/process. A non-workspace GitHub step
uses the ordinary workflow context and its configured queue.

Sessions are created lazily from the base workflow context, retained across
graph loops and waits on other workers, and completed on exit. Use native
Temporal task-queue distribution and session admission. Multiple workflow
sessions may share one worker process; its existing activity concurrency limits
how many business activities run at once. Do not introduce a one-workflow-per-
worker reservation or the proposed `session.capacity` YAML field. New sessions
can be distributed across replicas; established sessions remain pinned. Use the
existing workflow execution timeout for the session lifetime, the selected step
schedule timeout for session creation, and the SDK heartbeat default. No new
timeout/capacity configuration block is introduced.

Acquire a workspace lease during each activity and stop/join writable
subprocesses before releasing it. Different executions have separate directories
and native homes. Preserve files until explicit retention cleanup; session
completion does not itself delete them.

Process death or session expiry fails the session. There is no transparent
reassignment with a fresh directory. Local disk surviving restart does not
automatically resurrect a failed Temporal session. Cross-worker restore and a
recovery API are outside this iteration; failures must retain enough local state
for diagnosis.

## Explicit operations

Proposed operation names are `workspace.prepare`, `git.commit` and `git.push`,
alongside existing agent, PR and CI operations. Each new executor schedules
exactly its one activity.

Preparation supports initialization from the configured repository/base, an
exact already-published candidate from that repository, or an exact committed
candidate in another declared workspace on the same selected worker. The local
case must not require a GitHub push and excludes dirty/untracked source changes.
Reject local source-workspace references across worker definitions; a different
worker can instead fetch an already-published candidate, as existing Git
materialization allows. Validate repository, ownership and exact commit identity
in every case. Source and destination workspaces must differ for local copying.

A later explicit prepare visit authorizes refreshing that named directory to the
newly requested source, including discarding destination working changes. Stage
and verify the new checkout before replacing the old directory; retain prior
invocation metadata. This is how a graph requests a clean checkout again after a
revision. Retrying the same prepare invocation instead reconciles that
invocation and must not reset work performed afterward. Missing established
state on retry is an error, not permission to recreate it. A retained agent
conversation remains associated with the selected workspace/step; its next turn
must receive the refreshed source context, or the author can choose fresh mode.
The builder chooses Git materialization and atomic replacement mechanics while
preserving those properties.

Agent steps operate in the selected directory and return their contract's
accepted answer plus workspace reference. They do not implicitly commit or
publish. Different configured agent steps can use one checkout while keeping
distinct histories.

Commit returns an exact candidate and workspace reference. Proposal: `committed`
and `unchanged` outcomes; an unchanged tree reuses HEAD rather than creating an
empty commit. The graph explicitly routes both. Reuse current commit intents and
commit-message validation rather than delegating commit mechanics to the model.

Push reconciles the exact candidate and returns publication confirmation. Retain
protection against unrelated remote movement; do not force-push unexpected
changes. PR/CI steps consume candidate references as today. A local candidate
does not itself prove publication, and a workspace reference does not assert
clean files or passing checks.

The runtime does not insert Git operations, review gates or CI reruns. Review
may edit as it does today; configured outgoing routes decide what happens
afterward. Validate that a supplied CI report describes its stated candidate,
without requiring workflows to supply passing CI or treating an earlier SHA's
checks as evidence for later edits. A terminal outcome means the configured
graph ended, not that unrequested operations occurred.

## Explicit agent step types and composed settings

User-directed amendment: workflow steps use `type` to select an explicit step
type, replacing `operation` without a compatibility alias. Agent types are:
`agent.implement`, `agent.review` and `agent.report`. Each step type owns its
input, output, outcome and validation contract. Group their owning packages
under `internal/workflows/steps/agent/{implement,review,report}`. Remove
`agent.run` and its `result_contract` selector; do not introduce a replacement
`contract` selector or compatibility aliases. Workflow task bindings supply
values for the selected step type's declared inputs, such as `task_title` and
`candidate`.

Keep the existing typed owning modules and shared agent briquettes. Every configured
step schedules one business activity. A named agent selects a reusable harness
configuration and provider/model/effort/instructions. Supported step overrides,
task inputs, workspace and conversation mode compose with that definition.
Selecting a step type does not select an agent, worker, model or directory.
Worker capabilities advertise each explicit type and register only its
corresponding activity.

Remove the hidden Git activity sequence from agent executors; preparation,
commit and push remain explicit operations. No new user-defined schema language
is added. Keep existing report artifact publication and receipt behavior within
its single report activity.

## Amendment: reusable harnesses and named agents

### Intent and selected approach

Reuse a configured harness across agents with different models and instructions,
and run those agents on the same pinned worker without copying the workspace.
Harness configuration includes MCP and native tools, native execution settings
and permissions. An agent is a composition of a harness reference and model
configuration plus reusable role instructions. Its effective capabilities come
from its selected harness.

The discussion selected named factory `harnesses` and `agents`. Embedding a
separate harness configuration in every agent was considered, but duplicates
configuration when only the model or instructions differ. Keeping an agent on
the worker was also considered; that couples reusable agent composition to
placement and would still require repeated step overrides across workflows.

This amendment adds factory configuration and per-activity harness selection. It
does not change directory identity, Temporal affinity, graph ordering,
activity/step contracts, receipts or the simplified retry behavior.

### Proposed factory contract

Keep the existing `model_providers` and `mcp_servers` connection catalogs.
Credential fields remain environment-variable names, not credential values.
Harness `tools` selects MCP servers and their enabled tools from that catalog,
using the existing selection semantics. Native built-in tool selection stays in
the matching harness's native settings, such as Claude `settings.tools`.

Proposed spelling, abbreviated to show composition rather than a runnable
factory file:

```yaml
harnesses:
  codex-standard:
    type: codex
    settings:
      approval_policy: never
      sandbox_mode: danger-full-access
      multi_agent: true
    tools:
      trollee: [ListIssues]

  claude-standard:
    type: claude
    settings:
      permission_mode: bypassPermissions
      tools: [default]
    tools: {}

agents:
  implementer:
    harness: codex-standard
    provider: codex
    model: coding-model
    reasoning_effort: high
    instructions: |
      Make focused changes and verify the requested behavior.

  reporter:
    harness: codex-standard
    provider: codex
    model: reporting-model
    reasoning_effort: medium
    instructions: |
      Investigate the task and explain findings with evidence.

  reviewer:
    harness: claude-standard
    provider: claude
    model: review-model
    reasoning_effort: medium
    instructions: |
      Review correctness and regression coverage with concrete evidence.
```

The models above are illustrative. Shipped defaults continue using the existing
Codex model and native execution permissions; this does not silently switch the
production reviewer to Claude. Cross-harness execution is tested explicitly.

Changing model or instructions does not require another harness definition.
Changing native policy or a default tool selection uses another named harness
configuration, even when both configurations use Codex. Do not add harness or
agent inheritance, an `extends` mechanism, or a generic permission language.

Only the native settings for the selected harness type are accepted. Reuse the
existing supported option values and defaults. A shared harness's configured
settings apply to each referencing agent unless an already-supported invocation
override changes its MCP tool selection, as described below. Native permissions
cannot be overridden by a workflow step.

### Proposed workflow contract and overrides

```yaml
workspaces:
  working: {worker: development}

steps:
  - id: implement
    type: agent.implement
    agent: implementer
    workspace: working
    conversation: resume
    agent_overrides:
      reasoning_effort: high
    # Ordinary task bindings, routes and policies are omitted.

  - id: review
    type: agent.review
    agent: reviewer
    workspace: working
    conversation: resume
```

`agent` becomes a required named reference on agent steps. The former inline
`agent` override object and worker `agent` default are removed, with no
compatibility reader or implicit fallback.

Proposed spelling: `agent_overrides` retains the existing per-step model,
reasoning-effort and MCP-tool overrides. Omitted values inherit the named
composition; an explicit empty `tools` map disables MCP, and a nonempty map
replaces the whole MCP selection with validated catalog tools. These are
invocation-local overrides, not edits to the reusable harness definition. A
workflow cannot override the harness reference, provider or native execution
settings through this object; select another named agent for those changes.

Reusable agent instructions accompany the step's existing typed prompt as a
separately labeled section. They do not replace the step type's task/output
contract or explicit Git restrictions. Existing workflow `with.instructions` and
repository-specific instruction replacements retain their behavior and remain
task-specific. Their replacement does not erase the agent's reusable
instructions. Exact internal prompt assembly is left to the builder.

### Execution and state

Resolve and validate named references when loading the catalog. Freeze the
selected names and detached effective configuration at submission, including
agent instructions, provider/MCP connections and native settings. Later factory
edits affect subsequent submissions, not existing executions. Workers resolve
credential values at invocation time as they do now.

The agent briquettes selects the native adapter from that activity's frozen harness
configuration. A Codex activity can be followed by a Claude activity in the same
directory on the same pinned development process. There is no fixed production
backend selected for the worker's whole lifetime and no silent fallback to
another harness. Preserve explicit test/mock substitution for the existing mock
integration deployment.

Conversation state remains per execution/workspace/step and effective runtime,
not per named agent or shared harness. Two steps selecting the same agent do not
share conversations automatically. Switching harnesses or incompatible
configuration cannot resume another harness's native history. Preserve the
current explicit mismatch/missing-state failures and native CLI version pins.

The worker's container/OS permissions and supplied credentials remain its actual
execution boundary. A named harness can request native restrictions within that
environment; sharing a worker still does not create OS isolation between agents.
No extra permission-admission framework is added.

### Builder choices and review points

The selected composition and ownership above came from the discussion. The
concrete `harnesses.*.settings` shape, `agent_overrides` spelling, separately
labeled agent-instruction section and retaining existing connection catalogs
were presented and approved with this amendment. Go interfaces and module
decomposition remain builder choices within those public contracts.

Verify harness reuse with different models, independent tool configuration,
Codex-to-Claude execution in one workspace, detached settings after submission,
invalid references/settings, instruction composition and unchanged per-step
conversation/receipt isolation. Do not broaden permissions or change the shipped
model/harness selections as part of this refactor.

## Agent conversations

Proposal: `conversation: fresh | resume` on workspace agent steps, with `fresh`
as the default. Retained identity includes execution, workspace, configured step
ID and frozen runtime identity. Repeated visits resume that step's conversation.
Different steps do not implicitly share a conversation merely because they share
files.

Persist the exact native session ID and native history outside the checkout.
Never discover the latest session or use another step's home. Validate
compatible runtime identity and regenerate frozen harness settings for each
invocation, resolving current credentials without writing credential values into
manifests. Missing or ambiguous established native state fails explicitly rather
than silently starting over.

Each resumed turn receives current workspace/candidate context and configured
incoming feedback. Old history is not proof of current file state. Preserve
output-schema validation and model/tool/execution policy on every turn. Native
processes exit and join at activity boundaries; continuing a conversation does
not require an idle process.

Verify fresh/resume behavior against production-pinned CLI versions before
relying on resume flags or schema support. Any version update must be explicit
and pinned. Extraction of native identity and private configuration regeneration
is left to the builder through existing adapters.

## Receipts and interrupted work

Keep receipts immutable under original invocation identity and exact input
digest. Shared directories and retained conversations must not merge different
visits' completion records. Accepted answers remain independently recoverable
before final receipts are durable.

Before another native turn, acquire ownership, validate the request, and recover
any exact accepted/completed result. Returning historical data must not reset a
directory that has advanced. Receipts are not backups: they cannot hide loss of
the established checkout or native state required for subsequent mutation. Keep
invocation metadata and current workspace state separate.

Capture native session identity as soon as emitted. Acceptance followed by a
lost response uses the existing accepted-answer and completion receipts without
another agent invocation. Temporal identifies activity retries and graph visits.

User-directed simplification: do not add a separate turn journal, accepted-turn
flag, or custom recovery prompt. After an unfinished attempt, stop and join the
old process, preserve the files, and retry with the same configured task and
feedback. Resume the recorded native conversation when configured. Let the agent
inspect the current directory and continue. Unfinished model work may repeat;
this does not promise exactly-once execution.

Retain commit intents and push reconciliation under their explicit step
identities. Preserve cancellation/error classification and bounded I/O. Native
identity persistence remains worker-owned and separate from invocation receipts.

## Observation, cutover and documentation

Each step visit, activity attempt and captured invocation retains its own
identity. Native conversation ID is additional correlation, not a replacement
for capture-session IDs. Temporal session-management activities must not become
phantom business steps. Replace composite-phase history mapping with mappings
for the new standalone steps.

Use a clean cutover: replace the current contracts, executors and registrations
directly. Do not add backward compatibility, dual workflow registrations, legacy
phase interpreters, old-schema adapters or old-history replay support. Target
newly started executions. Replaying pre-cutover executions is outside the
contract. No automatic termination, database reset or history deletion is part
of implementation; deployment must cut over without resuming old runs.

Update existing owning guides: README for setup, workflow-contract for
configuration and operations, how-it-works for architecture, events for
correlation, and storage-and-recovery for local state and worker-loss limits. Do
not assume database or REST changes; follow repository OpenAPI/generation and
migration rules if implementation requires any.

Sharing a worker environment does not create independent operating-system
permissions between agent roles. Factory harness definitions retain native
execution-policy authority; the deployed worker controls its environment and
credentials. A separate security worker remains available when a genuinely
different environment is wanted; a clean directory alone does not require one.

## Verification

- With real Temporal and two identical replicas, steps using the same worker
definition stay on one selected process across shared and clean directories.
Other worker types route independently.
- Shared steps see the same tracked/untracked files across visits. Clean
preparation uses the exact local commit without a push, omits dirty/untracked
edits, and leaves the original checkout intact.
- Two executions do not share files, conversations or receipts. Test arbitrary
step names rather than special implementation/review dispatch.
- Each configured step maps to one activity type. Retry/polling repeats only
that activity; session infrastructure is excluded from business history.
- Different configured graphs can include/omit/reorder explicit Git/CI
operations without runtime-injected steps. Preserve CI-before-review only in the
existing example's configuration.
- Lost accepted-answer, commit and push responses reconcile without duplicate
accepted turns, duplicate commits, force push or erasing later edits. Input
mismatch is an error.
- Fresh mode stays ephemeral; resumed steps retain independent histories,
schemas and settings. Cancellation joins writers before ownership changes.
- Missing established state, expired sessions and worker death fail explicitly
without silent checkout recreation or reassignment.
- New standalone operations and repeated native conversations project as
separate visits/attempts, with no composite-phase compatibility layer.

Use beside-module unit tests and the existing integration suite for composed
Git/process/Temporal behavior. Run existing CI entry points and authorized smoke
checks for the pinned CLIs. Report unavailable verification explicitly.

## Builder discretion

The builder owns internal interfaces, file decomposition, atomic receipt and
manifest writes, and CLI argument parsing within these contracts. New storage
infrastructure, timeout policy, workflow-imposed policy, unrequested capability
expansion, silent recovery fallback or removal of current reviewer editing
requires a design change.
