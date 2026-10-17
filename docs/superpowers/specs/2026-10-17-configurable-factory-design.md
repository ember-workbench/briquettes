# Configurable serial software factory

Status: implemented initial design; see the final scope amendment in the implementation plan.

The [deployment revisions](2026-10-17-deployment-revisions-design.md) supersede
this historical design’s deferred PR creation and workflow-specific CI policy.

## Goal

Evolve the Go/Temporal starter into a small configurable factory. YAML composes
serial steps using reusable personas. Development and platform triage are example
workflows; the engine must not assume every job implements and reviews code.
Build this directly on the Temporal Go SDK, without Zigflow.

Preserve HTTP and A2A ingress. Give each job/persona pair a persistent workspace,
start a fresh agent session for every invocation, and retry failed operations
without repeating completed agent work. Separate jobs can run concurrently,
subject to worker capacity. Parallel steps within one job are deferred.

## Boundaries

| Component | Owns |
| --- | --- |
| API | Load and validate configuration files; accept, query, and cancel jobs over HTTP/A2A |
| Orchestrator | Interpret the recorded workflow, route steps, enforce loop bounds, and collect results |
| Activity worker | Execute permitted Go activities; launch a configured persona only for agent operations |
| Deployment | Supply configuration, worker identities, storage, credentials, and access controls |

## Code quality requirements

Readable code and clear responsibility separation are acceptance criteria, not
cleanup work to defer until after features. Preserve the direction of the cleanup
in commits `7751f9e`, `dab4874`, and `996a74e`:

- Keep API, orchestrator, and worker entry points separate. Each wires only its
  own dependencies. A configurable persona worker must not become a combined
  API/orchestrator/worker binary with service-role switches.
- Keep workflow parsing/validation separate from Temporal execution. The
  orchestrator schedules operations; it does not launch harnesses or run Git.
  Harness adapters own CLI invocation, not business routing or workspace policy.
- Use focused packages named for their responsibilities and small, explicit
  input/output contracts. Shared contracts contain data and stable names, not
  service implementations or infrastructure dependencies.
- Prefer direct Go control flow and concrete types. Introduce an interface only
  at a real dependency boundary that needs substitution. Avoid reflection-based
  dispatch, speculative plugin frameworks, catch-all managers, and widespread
  untyped map plumbing.
- Prefer a little straightforward wiring duplication over a shared startup
  framework that couples independent services. Helpers must clarify behavior,
  not merely rename one SDK call or hide execution order.
- Let Temporal own orchestration retries and history. Any additional receipt,
  lock, heartbeat, or process supervision must address a specific requirement
  that Temporal does not supply. Keep it local to its owner and verify the
  failure scenario; do not recreate a scheduler or generic process framework.
- Comments explain responsibility, invariants, and recovery behavior. Errors
  identify the failed operation and retain the underlying cause. Configuration
  belongs with its consumer, without fallback chains that hide mistakes.
- Implement in small, reviewable changes. Verify behavior at boundaries,
  especially retries and session/workspace isolation. Passing tests alone does
  not establish maintainability; review dependencies, naming, control flow, and
  unnecessary abstractions before calling a change complete.

## Configuration loading

The application expects workflow YAML in a configured directory. It does not
care how files arrive. ConfigMaps are the intended Kubernetes delivery mechanism,
not an application dependency. There is no configuration editor, Kubernetes
controller, or Kubernetes API integration in the first version.

Load and validate configuration at startup; invalid configuration prevents job
acceptance. Reloading requires restarting the application initially. Each accepted
job records its resolved workflow and public worker/persona descriptors, including
their configuration revisions. Changes to files affect later submissions, not existing
jobs. Secret values never enter workflow definitions or Temporal history.

## Workflows and personas

### Development workflow inputs

The development workflow declares these inputs; they are not mandatory fields
for unrelated workflows such as platform triage:

| Input | Requirement | Meaning |
| --- | --- | --- |
| `task` | Required | Requested change and any additional instructions |
| `repository` | Required | Canonical GitHub HTTPS repository URL |
| `base_branch` | Required | Branch whose resolved commit initializes the workspace |
| `working_branch` | Optional | Job-owned branch; defaults to `factory/<job-id>` |
| `issue_url` | Optional | Trollee kanban issue URL associated with the work |

HTTP submissions carry these under `inputs`; A2A factory metadata carries the
same fields. Workflows explicitly bind the issue URL into the agent steps that
need it. Passing a URL does not grant Trollee access or automatically fetch the
issue in the API/orchestrator. A persona with the required Trollee integration
can read it during its activity. The URL is a reference, not a promise that the
issue's contents are frozen. Reading or updating issues requires the appropriate
worker capability; supplying a URL does not authorize moving or closing an issue.

Example development submission:

```json
{
  "job_id": "fix-slugify",
  "workflow": "software-change",
  "inputs": {
    "task": "Fix Slugify handling of repeated separators",
    "repository": "https://github.com/example/project.git",
    "base_branch": "main",
    "working_branch": "factory/fix-slugify",
    "issue_url": "https://trollee.example/issues/123"
  }
}
```

The example issue URL is illustrative; the application must not hardcode a
Trollee hostname or assume an issue URL path shape. The proposed
[workflow and worker contract](2026-10-17-workflow-contract.md) defines the YAML,
bindings, prompt composition, and operation messages. Its
[complete development example](../../../config/workflows/software-change.yaml) includes bounded
revision routes and a push before GitHub CI inspection. Patch export is an
optional operation for manual handoff, not part of this development workflow.

### Workflow structure

A workflow has a schema version, name, starting step, named steps, and terminal
outcomes. Each step declares:

- A registered operation and the worker that executes it; agent operations also
  select a persona.
- Literal parameters and explicit input bindings.
- Routes from named operation outcomes to another step or a terminal outcome.
- A positive maximum visit count and the terminal outcome when it is exhausted.
- Validated execution/queue timeouts and a bounded activity retry policy.

A worker descriptor gives its stable ID, task queue, configuration revision,
supported operations, and workspace ownership. A separate persona descriptor
gives instructions and permitted agent result contracts. Its assigned worker
loads native harness settings from supplied configuration. Different workflows
can reference the same persona. Adding a persona using existing operations means
adding configuration and deploying the generic worker, with no persona-specific
Go code. Adding a new kind of operation can require code.

The API validates references against supplied worker and persona descriptors; it
does not discover pods or provision workers. Workers reject wrong-worker,
wrong-persona, or incompatible configuration-revision requests. A configured
worker may be offline: its tasks
remain queued until its queue/execution deadline expires.

Workflow configuration can select permitted capabilities but cannot grant new
credentials, tools, or network access. Deployment owns enforcement. Profiles,
prompts, and task queue names alone are not security boundaries.

The operator owns agent tool/network/credential restrictions. The application
automates commit, push, CI inspection, and eventually PR creation as ordinary
activities driven by recorded inputs and outputs. Agents propose changes and
metadata; they do not choose executable commands, grant themselves capabilities,
or perform publishing as part of their model/tool conversation. Keep this
separation explicit even if activities share a worker process with a harness.

## Serial steps and bounded loops

Use a small Go interpreter: schedule one activity, await its result, select the
route matching its named outcome, and repeat. No arbitrary expressions, embedded
scripts, nested workflows, or parallel joins belong in the initial language.

Every step defaults to one allowed visit. Steps revisited by a loop explicitly
raise that bound. All bounds must be finite; reaching a step whose visits are
exhausted completes with its declared limit outcome. Activity attempts do not
consume additional visits. Unknown outcomes are contract failures, not implicit
success or a default route.

The bundled development workflow has this flow:

```text
prepare -> implement -> commit -> push -> GitHub CI -> review -> approved
               ^                             |          |
               +------------ failed ---------+          |
               +------------ changes_requested --------+
```

Preparation occurs once. Implementation, commit, push, checks, and review allow up to
three visits by default; exhaustion reports `changes_requested`. Approved review
finishes the job; code has already been pushed to the job branch for CI. The existing `max_rounds` input
can lower the bundled workflow's revision bound, up to its configured ceiling;
it is not a generic interpreter requirement. A triage workflow can instead run
an investigator and reviewer and finish with a report, without Git or Go tests.

Each activity returns a typed result containing a named outcome, bounded data,
and artifact references. Input bindings select declared job inputs, the incoming
step result, or explicitly named prior step outputs. Named outputs resolve to the
latest successful visit; history retains all visits. Missing required inputs fail
explicitly. Backward bindings must be optional with a literal first-visit default.
Revision feedback travels on the rejection edge into the next implementation
visit, rather than selecting a potentially stale rejection from another step.
The interpreter validates bindings and outcome routes before starting work.

A logical invocation is identified by job ID, step ID, and visit number. A retry
keeps that identity; a revision increments the visit number. Activity attempt is
separate. Disable whole-workflow automatic retries so they cannot restart all
steps. Workflow code operates only on recorded configuration and results; file,
network, Git, and harness operations belong in activities.

## Workspaces, sessions, and handoffs

Workspace identity is `(job ID, persona ID)`. Each worker stores job directories
under a deployment-supplied persistent root. Retry and revision reopen the same
workspace, preserving partial edits. They never automatically reset, clean, or
pull over unfinished work. Initial repository preparation records the base
commit; later upstream integration and conflict resolution are deferred.

Each agent invocation uses a fresh process and session directory. Do not resume
conversations, restore automatic memory, inherit another persona's configuration,
or load previous harness logs as context. Supply persona instructions, the task,
explicit artifacts, and relevant retry/review feedback. Existing Codex ephemeral
and Claude no-session-persistence behavior remains part of the harness adapters.

Workspaces are mutable; committed candidates are immutable. Implementation validates
and durably records the accepted summary and commit message before mechanical Git
commits under the same workspace lease. Success requires a committed candidate and
clean tracked/nonignored worktree. Before answer acceptance a retry may invoke a
fresh agent with partial edits; after acceptance it resumes commit reconciliation.
Prepared commit identity and completion receipts avoid duplicate commits after lost
replies. No full-worktree archive is created.
Push consumes that exact commit and the configured job branch. It does not
regenerate a message, re-query an agent, or accept agent-generated Git commands.

A candidate consumer fetches the exact published commit into its own workspace
using the same Git transport as prepare and push. Publishing is an explicit
workflow operation; consumers never implicitly push or use a moving branch tip.
A reviewer does not mount the coder's writable workspace. Later candidates replace the review
checkout while reviewer notes remain separate. Handoffs exclude session homes,
credentials, and harness configuration. Local producer filesystem paths are not
cross-worker contracts.

Recovery metadata belongs on the owning persona's durable storage. Optional reports,
patches and logs use the artifact store; serving them through the API requires a
separately configured read path to those objects. Core submission, status and
cancellation use Temporal, and candidate handoff uses Git. Neither requires an API
mount of a persona workspace or a shared artifact volume.

## Activity boundaries and recovery

Start with these registered operations:

Only `agent.run` launches an agent. Checkout/fetch, branch naming/creation,
commit, CI inspection, patch export, and push are ordinary Go activities with explicit
inputs and results. A worker process may register both kinds without involving
an agent in its non-agent operations. Routing an operation to the coder worker
means running code where the coder's private workspace is available; it does
not mean asking the coder agent to execute it.

Custom non-agent activities are supported through normal Temporal activity
registration plus an explicit typed contract/dispatch entry in the factory.
This requires code for a new operation, but no interpreter redesign, persona,
or prompt. Workers that only run non-agent activities need no harness or model
configuration. External operations can still fail or observe changing state;
keep reconciliation and idempotency requirements even though no model is used.

| Operation | Durable result |
| --- | --- |
| Prepare workspace | Workspace identity and recorded repository baseline |
| Run agent | Structured response and committed candidate (implementation), or report/review |
| Commit workspace (optional standalone activity) | Canonical repository, branch, and candidate/base commits |
| Inspect GitHub CI | Pending/pass/fail, run identity, feedback, and run/job links |
| Push branch | Canonical repository, job branch, and published commit |
| Export patch (optional) | Patch artifact for identified commits |

Review is an agent invocation with a review result contract, separate from
GitHub CI. The initial check operation inspects a configured GitHub Actions
workflow for the exact pushed commit using the `gh` CLI on a non-agent worker.
It does not run tests locally. A pending run causes a Temporal timer followed
by another short inspection activity, within the same bounded step visit.
An overall polling deadline prevents indefinite waiting. Failed CI routes to
revision; agent approval cannot override it. Missing runs remain pending until
the deadline, rather than being treated as passing. The repository workflow
must be configured to run on job-branch pushes; the initial operation does not
create PRs, dispatch workflows, or request reruns. Workflow file and required
job names come from trusted workflow configuration.

The CI worker has its own GitHub Actions read access and installed `gh` CLI;
the coder does not need its credentials. Git URL rewriting does not authenticate
GitHub API calls. Other check integrations can be added as typed activities
without changing workflow routing semantics.

A commit, export, or push failure retries that operation. It does not return to
implementation. Commit/export reconcile prior receipts after a lost response;
push checks whether the intended commit is already on the remote job branch.
Unexpected remote changes are explicit conflicts. No force pushes, branch
deletions, or base-branch pushes are part of the worker operation.

Long-running activities heartbeat and observe cancellation. The worker supervises
and stops the full process tree and holds exclusive workspace ownership while
it can write. A retry cannot acquire that workspace just because the prior
Temporal attempt timed out. Deployment must prevent independent worker instances
from writing the same storage without equivalent fencing.

Initially use one durable worker identity per persona, with one active activity
at a time. Replicas with unrelated private storage cannot poll the same queue
and preserve workspace continuity. Multi-replica affinity/fencing is deferred.
Workers for different personas can still process independent jobs concurrently.

Infrastructure retry exhaustion fails at the current operation, preserving
workspace and artifacts. Business rejection follows workflow routes. Missing
storage/artifacts fail clearly rather than silently rerunning completed agents.
A UI/API to resume terminal workflows is deferred; duplicate submission keeps
first-submission-wins behavior.

## Integration and compatibility

Keep the intentional agent gateway configuration. Workers use canonical GitHub
HTTPS remotes; deployment supplies Git URL rewriting to the existing Git proxy.
The workflow interpreter contains no gateway transport or Kubernetes logic.
The proxy is Git transport, not a GitHub API/MCP endpoint, and does not itself
supply persona-specific authorization.

PR creation remains a future separately authorized activity scheduled by the
orchestrator. The orchestrator's workflow code never calls GitHub directly;
coders need no PR-management credentials. No homelab infrastructure changes are
part of this implementation.

When added, PR creation follows the same contract: consume a recorded published
branch/commit, configured base branch, and explicit title/body data; return the
PR identity/URL durably. Reconcile an already-created PR after a lost response.
An agent may propose title/body text, but the publisher activity controls the
operation and repository/branch selection. This does not add PR creation to the
first implementation scope.

Register the interpreter under the versioned workflow name `FactoryWorkflowV1`.
The original PoC workflow, activity handlers, transports, and compatibility
services were removed at the user's request; no pre-v1 jobs need support. Expose workflow name/revision,
current step, visit, state, artifacts, and useful failure details through the
shared HTTP/A2A job boundary. Keep a mock development example. Artifact downloads
resolve trusted IDs through artifact storage, never arbitrary supplied paths.

## Verification

Verify serial routing and bounded loops using Temporal's Go test environment.
Use fake harnesses, local Git repositories, and injected failures to establish:

- Development and triage definitions reuse personas without application changes.
- Invalid definitions, bindings, operations, and persona revisions are rejected.
- Configuration edits do not change accepted jobs.
- Retries/revisions preserve files and use fresh sessions with explicit feedback.
- Separate workers exchange immutable artifacts without shared workspace paths.
- Commit, export, and push failures do not repeat completed agent work.
- Lost responses reconcile receipts/remote refs; overlapping attempts cannot write.
- Cancellation stops subprocesses; restart reopens durable workspaces.
- HTTP/A2A preserve submission, status, cancellation, and deduplication behavior.
- Completed configured workflow histories replay without nondeterminism.

Run the bundled mock workflow through Compose for end-to-end validation without
model calls or writes to a live repository. Kubernetes resource provisioning,
parallel steps, arbitrary expressions, hot reload, workflow editors, distributed
workspace fencing, automatic rebasing, PR integration, and session resumption
remain outside the initial implementation.

## Reference material

The adjacent homelab `apps/base/ai-work/` configuration illustrates persona
configuration and per-worker storage; it is not a factory dependency. Its
`infrastructure/agentgateway/routes/git/` files define the existing Git proxy.
Only local source was inspected; no cluster or secret store was accessed.

- [Temporal workflow determinism](https://docs.temporal.io/workflow-definition)
- [Temporal activity failure detection](https://docs.temporal.io/encyclopedia/detecting-activity-failures)
