# How briquettes works

Briquettes runs a configured sequence of work on Temporal. A caller chooses
an available workflow and supplies its inputs. Ordinary Go activities prepare
repositories, commit, push, create PRs, and inspect CI. Agent activities invoke a fresh agent session with
workflow-defined instructions to implement, review, or report.

This guide describes the current implementation. Start with the diagrams, then
follow the source links for the recovery and ownership details. For running the
application, use the [README](../README.md); for the complete configuration
language, use the [workflow contract](workflow-contract.md).

## The components

```mermaid
flowchart LR
    Caller[Caller] -->|HTTP or A2A| API[API]
    Configuration[Factory configuration and workflow templates] -->|Load and validate at startup| API
    API -->|Save plan and frozen run before start| Database[(API PostgreSQL)]
    API -->|Frozen run and status requests| Temporal[(Temporal)]
    Temporal -->|Workflow tasks| Orchestrator[Serial graph interpreter]
    Orchestrator -->|Schedule activities and timers| Temporal
    Temporal -->|Coder queue| Coder[Coder worker]
    Temporal -->|Reviewer queue| Reviewer[Reviewer worker]
    Temporal -->|GitHub queue| GitHubWorker[GitHub worker]
    Coder -->|Automatic completion push| Git[(GitHub repository)]
    Git -->|Fetch candidate SHA| Reviewer
    Reviewer -->|Automatic completion push| Git
    GitHubWorker -->|PR creation and CI inspection| GitHubAPI[GitHub API]
    Coder --- CoderFiles[(Coder private storage)]
    Reviewer --- ReviewerFiles[(Reviewer private storage)]
```

The **API** validates submissions, resolves the named repository workflow and its template, and starts runs. It also
translates status and cancellation requests. HTTP and A2A use the same run
service. Submission saves a plan and run atomically before the synchronous
workflow start; a 202 response confirms acceptance by Temporal. The
**orchestrator** follows graph edges using recorded inputs and results. It performs no Git commands, model calls, or filesystem reads.

A **worker** polls its declared task queue and executes its independently configured handlers, selected by workflows. Workflow YAML defines coordination and operation inputs.
Factory configuration also defines model providers, MCP connections, and agent
defaults; agent steps may override model, reasoning effort, and selected MCP tools.
Credentials, sandbox policy, and storage remain owned by the deployment. Tool
selection does not grant credentials or restrict the agent's built-in shell and
filesystem tools. The GitHub worker executes mechanical PR and CI
operations without loading a model harness. Agent workers invoke a fresh model
session for implementation, review, or report, using fixed result schemas and
project instructions selected by the step.

The interpreter waits for one step before proceeding to the next. This is serial
execution within a run. Separate runs can be active concurrently; workers apply
their own concurrency and workspace ownership limits.

Sources: [API submission](../internal/api/submission.go),
[orchestrator](../internal/orchestrator/workflow.go),
[worker composition](../cmd/worker/config.go), and
[activity registration](../cmd/worker/register.go).

## From a request to an execution

A typical request looks like this:

```json
{
  "run_id": "readme-change-1",
  "repository": "homelab",
  "workflow": "maintenance",
  "inputs": {
    "working_branch": "feature/readme-change",
    "task_title": "Add a concise README describing the program and run command"
  }
}
```

The request selects configured repository and repository-local workflow IDs.
The API resolves its template, applies per-step instruction replacements, and
supplies repository URL/base branch from configuration. Input declarations enforce
required fields, types, defaults, and unknown-key rejection. Software-change asks
the caller for a task title and working branch. Task description is optional; callers cannot override repository context.

The API freezes a detached definition, effective instructions, normalized inputs,
selected identities, resolved agent settings, configuration digest, and worker
metadata in a run snapshot in PostgreSQL, alongside a plan containing the
supplied repository/workflow selection and inputs. It then starts Temporal with
that snapshot. Agent settings include the selected model, provider, and
MCP connections. Credential references contain environment variable names, not
secret values; workers resolve the current values when invoking the agent. The
snapshot digest includes execution-specific inputs. Editing configuration cannot
rewrite an accepted execution; workers still require compatible revisions.

These identifiers have different jobs:

| Identifier | Chosen by | Purpose |
| --- | --- | --- |
| Repository workflow ID | Main configuration author; selected by caller | Selects a named use of a template and its instruction overrides |
| Template ID | Template filename | Selects the shared graph and default instructions |
| Plan ID | API | Identifies saved repository/workflow selection and supplied input values |
| Run ID / Temporal Workflow ID | Caller, or generated by the API | Identifies one logical run and its private workspace paths |
| Temporal Run ID | Temporal | Identifies a particular execution record |
| Temporal workflow type | Application code | Selects the interpreter implementation, currently `FactoryWorkflowV1` |

A repeated submission with the same saved run ID reuses the original plan and
snapshot rather than replacing its inputs. If start acceptance is uncertain, the
error includes the saved identities for an explicit same-ID retry. An ID retained
by Temporal for a different plan returns 409. An accepted response means Temporal
has accepted the run; it does not mean any worker has completed it.


Sources: [catalog resolution](../internal/definition/catalog_resolve.go),
[input validation](../internal/definition/resolve.go),
[snapshot freezing](../internal/definition/freeze.go), and
[workflow wire names](../internal/orchestrator/names.go).

The `definition` package owns this configuration preparation. `LoadCatalog` reads
the factory file and template directory and validates references and graphs at
startup. `Catalog.ResolveSubmission` applies repository context and instruction
replacements, validates inputs, resolves agent settings, and freezes the accepted
execution. Workers use `LoadFactoryWorkers` to read their capabilities without
loading workflow templates. `operations` declares each supported operation's inputs and results;
`definition` checks how the YAML uses them. The orchestrator runs the resulting
snapshot.

`definition` also owns [policy defaults and override resolution](../internal/definition/policy.go).
`definition.StepPolicy` contains the policy fields and `definition.EffectivePolicy`
applies defaults and step overrides. Domain messages live with their owners, such
as [Git inputs/results](../internal/gitops/messages.go),
[CI reports](../internal/githubci/messages.go),
[agent inputs/results](../internal/agent/messages.go),
[workspace identity](../internal/workspace/identity.go), and
[artifact references](../internal/artifact/reference.go).
[API messages](../internal/api/messages.go) describe submissions and status;
[definition models](../internal/definition/model.go) and
[frozen snapshots](../internal/definition/execution.go) describe configuration.
The small `execution` package owns shared invocation identity, progress, and
result history. There is no generic contracts package. Operation declarations
accept an operation name and its bindings; they do not depend on whole workflow
definitions or the API request type.

## The development workflow

The example [software-change graph](../config/workflow-templates/software-change.yaml)
currently follows this path. Commit and push are mandatory completion activities
inside each code/review step; the other edges are selected by configuration.

```mermaid
flowchart TD
    Code[Implement: checkout → agent → commit → push] --> PR[Create or reuse PR]
    PR --> CI{Inspect candidate CI}
    CI -->|Pending: timer then inspect again| CI
    CI -->|Failed: candidate + feedback| Code
    CI -->|Passed: inspected candidate| Review[Review: checkout → agent → commit → push]
    Review -->|Changes requested: published candidate + feedback| Code
    Review -->|Approved| Done[Finish approved]
    Code -.->|Configured visit bound exhausted| Limit[Fail with visit-limit error]
```

Revision bounds apply to the other steps too; the diagram shows the coding bound
for readability. Exhausting a visit bound fails the execution with the configured
limit outcome and final feedback in the error details. Ordinary terminal routes
still complete with their selected business outcome.

Review always commits and pushes its accepted result, including an empty commit
when it approves without edits. In this example, CI therefore certifies the input
to review, not the final review commit. The graph ends on approval without another
CI inspection or automatic merge; an additional gate is a workflow design choice.

Implementation and report agents return `completed`; reviewers return `approved`
or `changes_requested` with actionable feedback. Successful responses use receipts
for recovery. Invalid responses and operational errors use the activity retry
policy and fail the execution if recovery is exhausted. Review rejection
(`changes_requested`) remains a normal revision outcome until a visit bound is
reached.

Each new workspace-owning step visit creates its own directory. Preparation,
agent execution, commit, and push are private activities of one logical code
visit, sharing an explicit workspace reference and retrying independently.
A retry retains partial work; a loop back to coding prepares a fresh checkout
from the candidate explicitly bound by the workflow. No completion modifies
another visit's files or inserts additional business routes or CI gates.

A configured **step** chooses an operation, worker, bindings, routes, polling,
and execution limits. Names such as `implement` and `review` come from the
template; the interpreter does not attach behavior to those names. Several
steps can reuse the same operation with different instructions and inputs.

An **operation** has fixed typed inputs, exports, outcomes, and an execution
kind. An `agent.run` step selects the `implementation`, `review`, or `report`
result contract. Implementation and review use the fixed code-visit sequence;
report, PR, and CI each use a single activity. An **activity** is one scheduled
effect with its own retries. Workflow YAML connects operations; application code
defines their execution.

To follow a step in the code, start at
[configured-step validation](../internal/definition/operations.go), then
[operation declarations](../internal/operations/contracts.go),
[binding construction](../internal/operations/bindings.go), and
[execution dispatch](../internal/orchestrator/dispatch.go). Code-producing
operations continue through [the code-visit sequence](../internal/orchestrator/code_visit.go).

Agent steps use inline default instructions in template YAML. A named repository
workflow can replace instructions by agent step ID in the main configuration.
The effective text is frozen before execution; no new workflow instruction files
are loaded from target repositories. Existing accepted histories retain their
legacy instruction-file behavior for recovery.

For configured Codex steps, each invocation receives native settings generated
from its frozen runtime in a fresh private session home. Mounted native settings,
`AGENT_MODEL`, and `OPENAI_BASE_URL` cannot override that runtime. The shared
settings contract currently supports Codex and mock execution; Claude continues
through the legacy configuration path. See
[agent execution settings](workflow-contract.md#agent-execution-settings) for
inheritance and override rules.

For example, the PR step binds its candidate from `incoming.candidate`
and exports `url`. The checks step returns `checks` and `feedback`. A failed
checks edge makes that feedback the incoming result for coding:

```yaml
feedback: {from: incoming.feedback, default: ""}
```

The first coding visit has no rejection, so it uses the empty fallback. On a
revision, the coder receives the feedback from the edge just taken. A reference
such as `steps.review.feedback` could instead name an older visit; explicit
incoming bindings prevent that stale-feedback mistake. Named step outputs keep
their latest completed visit, while the returned history retains every visit.

Sources: [typed operations](../internal/operations/contracts.go),
[bindings](../internal/operations/bindings.go), and
[result validation](../internal/operations/results.go).

## An attempt, a poll, and a revision are different

| Mechanism | Trigger | What stays the same | What changes |
| --- | --- | --- | --- |
| Activity retry | Recoverable operation failure or timeout | Resolved request, step visit, receipt/intent identity | Temporal attempt number; a new agent session if agent work must run again |
| Poll | An inspection returns `pending` | Step visit and bound input | New inspection Activity ID after a durable timer |
| Revision | A configured failure/rejection edge returns to coding | Run, working branch, existing PR | Visit workspace, feedback, and candidate commit |

The interpreter forms Activity IDs from step, visit, and poll number. Temporal
manages attempts for each scheduled activity. Receipt identity deliberately
excludes that attempt number: a retry must reconcile the same logical side
effect. Polling has a deadline, and each graph step has a finite visit bound.

A push retry does not repeat a successful coding activity. A CI failure does
return to coding because the graph explicitly routes it there. An authentication
failure cannot be fixed by changing repository code and is returned as an
operational activity error.

Source: [step execution](../internal/orchestrator/dispatch.go).

## How coding becomes a committed candidate

Implementation and review each hold a private workspace lease while validating
checkout and running a fresh agent. Both return a durable accepted answer and a
proposed commit title; review also returns a decision and feedback. The agent
activity leaves its edits uncommitted.

The orchestrator builds the message from the commit title, a `Summary:` body,
and an optional `Review feedback:` section, then runs two separate mechanical
activities on the same worker:

1. Commit prepares a Git object, pins it with a private ref, and saves its intent
   before advancing the working branch. Recovery recognizes the parent or that
   exact prepared commit and rejects unexpected edits. With no file changes, it
   still creates an empty child commit containing the agent's explanation.
2. Push publishes that exact SHA and reconciles the remote branch on retry.

Each activity retries independently using the step's effective attempts and
timeouts. The fixed completion sequence is not part of workflow YAML. Internal
receipt identities are separate from the agent's identity, and routing occurs
only after successful publication. The step exports the published candidate,
working branch and proposed commit title together with the accepted answer.
Report-only agents have no Git completion sequence.

`operations` validates the agent activity's answer against its own result
shape. After push, it validates the complete operation result, including the
published candidate and branch, before the graph can route to another step.

The [Git activity adapters](../internal/gitops/activity.go) acquire leases,
handle invocation receipts, and map invalid input to Temporal errors. The
concrete [Git client](../internal/gitops/client.go) owns Git commands and
recovery under those leases. Agents receive its narrow checkout-verification
interface and do not call Git activities directly.

Local Git operations use the installed `git` CLI; PR/CI adapters call GitHub
through `gh`. The custom Go code coordinates visit identity, validation, recovery
records, and publication around those commands.

A candidate contains the canonical repository, baseline SHA, candidate SHA, and
working branch. Each code visit fetches that exact published SHA into private
storage on the supplied working branch and checks its baseline ancestry. Initial
branch clones use depth one without tags; candidate fetches start at depth two
and expand only as needed, with a maximum depth of 4096. An unverifiable baseline
fails instead of triggering an unbounded fetch. The review activity verifies the local
checkout matches the candidate; it never fetches or replaces files. Reviewers do not receive the coder's PVC,
a repository archive, or a moving branch tip as a substitute for the candidate.

A successful push reconciles the intended remote branch. PR creation then
reuses a matching open repository/head/base PR or creates one. A lost creation
response is followed by lookup so retries can recover its URL. An unexpected
head, closed/merged match, or ambiguous match is an error. The workflow does not
automatically merge PRs.

Sources: [implementation](../internal/agent/implement.go),
[commit recovery](../internal/gitops/commit.go),
[push](../internal/gitops/push.go),
[candidate fetch](../internal/gitops/materialize.go), and
[PR reconciliation](../internal/githubpr/activity.go).

Normal execution uses a **preparation staging directory** while initializing a
visit and a **visit checkout** that persists across that visit's activity retries.
Workflow YAML comes from the API's configured template directory, not a Git fetch.
Its source records configuration provenance using the catalog digest and template
path. The prepared source records where editing starts; the committed candidate
records its result; the expected published tip controls safe branch advancement.

The [Git recovery records](../internal/gitops/state.go) live beside the checkout.
The [private checkout copier](../internal/gitops/copy.go) preserves contained
relative and dangling links and safely replaces partial destination entries.
Process-group cancellation is shared through
[process.Run](../internal/process/run.go), used by Git commands and harness
execution so descendants stop before a lease is released.

## What survives a worker replacement

The coding workspace and the agent session have separate lifetimes. A fresh
session means a new native agent home and conversation; it does not mean deleting
or recloning the working files during a retry. A new visit gets a fresh workspace. One recovery path looks like this:

```mermaid
sequenceDiagram
    participant T as Temporal
    participant Old as Original coder pod
    participant Disk as Worker persistent storage
    participant New as Replacement coder pod
    T->>Old: Run implementation, attempt 1
    Old->>Disk: Write partial working files
    Note over Old: Fresh session A is active
    Note over Old: Pod stops before activity completes
    T->>T: Activity failure or heartbeat timeout permits retry
    T->>New: Same activity and visit, attempt 2
    New->>Disk: Acquire lease and inspect retained files
    Note over New: Start fresh session B
    New->>Disk: Save accepted answer and retained edits
    New-->>T: Return answer and proposed commit title
    T->>New: Run separate commit activity
    New->>Disk: Recover/prepare commit and verify clean
    New-->>T: Return exact candidate
    T->>New: Run separate push activity
```

Temporal keeps scheduling and results; durable worker storage keeps files. A
filesystem lock serializes cooperating writers on that storage. Deployment must
also terminate old processes and provide storage fencing across nodes; the lock
is not a general distributed fencing service. Cancellation of locally supervised
Git/agent commands stops their owned subprocess group before the lease is released.

| State | Owner and lifetime |
| --- | --- |
| Saved plans, frozen run snapshots, and recorded history | API PostgreSQL |
| Workflow scheduling and engine history | Temporal server |
| Coding checkout and partial edits | Run/owner/step/visit workspace on private durable storage |
| Accepted answer and prepared commit intent | Owning worker storage; used to reconcile retries |
| Completion receipts | Owning worker's configured receipt store, on its private durable storage |
| Published reports and artifact bytes | API artifact store; durable only if its supplied storage is durable |
| Agent session home | New directory per invocation; normally removed on return, never reused for recovery |
| Invocation logs | Retained beside the worker's workspace for diagnosis |
| Reviewer candidate checkout | One fixed checkout per review visit; sibling notes survive retries of that visit |
| Published candidate, PR, and check results | GitHub |

A process or pod loss can leave an old session directory behind. A retry creates
another directory instead of resuming it. Before an answer is accepted, recovery
may invoke the model again; after acceptance it can resume commit reconciliation
without another agent. Neither path promises exactly-once remote execution:
receipts, Git intents, and remote reconciliation make retries safe at their
specific boundaries.

Sources: [workspace leases](../internal/workspace/manager.go),
[session setup](../internal/harness/session.go),
[process supervision](../internal/process/run.go), and
[receipts](../internal/artifact/receipt.go).

## CI results and feedback

The sole CI activity, `InspectGitHubCIV1`, accepts an exact candidate and inspects
reported check runs, suites, and commit
statuses for the literal candidate SHA. It never chooses a recent green run on
another commit. Check runs select the newest result within each app/suite/name
identity, keeping distinct apps and suites separate. Commit statuses select the
newest result for each context; they do not distinguish producers within a context.

- No reported checks/statuses, or unfinished observed checks/suites, stay pending
  unless an observed failure already determines the result.
- Reported terminal checks must conclude success to pass. Skipped, neutral,
  cancelled, and timed-out checks do not count as success.
- Failures return check names, conclusions, URLs, output summaries/text, available
  annotations with file/line details, and available failed Actions log excerpts.

Coding receives the bounded feedback string through its explicit binding. The
review step can also receive the structured checks report. Feedback truncation
is marked, optional diagnostic fetch failures do not hide a CI failure, and the
encoded result is bounded before it returns through Temporal.

This simple policy cannot detect an expected check GitHub has not reported or
predict a check created after the inspection completes. It does not query branch
protection or require a separate repository policy file. Completed workflow
results are not automatically reopened by later external reruns.

Sources: [CI inspection](../internal/githubci/activity.go) and
[bounded diagnostics](../internal/githubci/diagnostics.go).

## Standalone configuration and homelab

The main [factory configuration](../config/factory.yaml) defines repositories,
named workflows, and worker capabilities. Each named workflow references a template
from [workflow-templates](../config/workflow-templates/) and may replace agent-step
instructions. Several uses of the same template can coexist in one repository.

API loads `FACTORY_CONFIG` and `WORKFLOW_TEMPLATE_DIR` at startup. Workers read
`FACTORY_CONFIG` and choose their capabilities using `WORKER_ID`, without loading
templates. Invalid references and definitions fail startup. Compose mounts these
files read-only; Kubernetes can project them through ConfigMaps. No Kubernetes
API or controller is required. Restart affected services to activate edits.

Configuration defines the UI repository list, including repositories with no
executions. The navbar selects repository context; one left-hand run list selects
the right-hand progress/output view. After fetching all history pages, the browser
selects the newest run. New run opens workflow selection and declared input fields.
REST submission needs no login for now; history intake remains authenticated.

Workflow parameters use `inputs.*`; `request.workflow` identifies the selected
repository workflow. Only explicit bindings enter activities. `incoming.*` reads
the preceding step's exports; `steps.<name>.*` selects a named step's latest exports.
Factory configuration owns model/provider/MCP defaults and template step overrides.
Homelab owns containers, credentials, sandbox policy, private storage, and any legacy
native settings. Its manifest rollout is separate from application configuration.
The orchestrator needs neither a catalog nor a repository mount.

Gateways are optional deployment choices. The checked-in Compose/factory files
use model and MCP gateways and a Git URL rewrite for the example homelab setup.
Briquettes can instead connect to a compatible model provider directly, use GitHub
without the rewrite, and omit MCP integrations. Those connections still need the
appropriate credentials. See the README's
[connection setup](../README.md#configure-agents-and-submit-work) for how to replace
the example endpoints and remove the Compose rewrite.

## How the dashboard gets run data

The dashboard lists saved runs from PostgreSQL. Run detail combines recorded
state with a current backend observation from Temporal, plus persisted execution
history and agent output. The API's collector reads Temporal history; workers
publish captured agent records and artifacts through authenticated HTTP, with an
outbox retaining pending records across retries. A processor turns the collected
records into queryable history and events in PostgreSQL. The saved run
includes `accepted_snapshot`, so the submitted title, description, inputs, and
effective configuration remain available alongside execution results.

The browser loads recorded history, follows saved and live events through SSE,
and refreshes status/history every five seconds while visible. Codex, Claude,
and mock output capture use the shared normalized event contract. Agent visit tabs keep implementation and review output separate; activity retries share
the same visit tab. The backend supplies operation, phase, and visit state; the
browser does not interpret Temporal activity names. SSE carries output events; status/history
refresh separately. Every submission saves a plan, but plan editing and the
proposed workspace UI remain future work.

The API requires `DATABASE_URL`, owns the PostgreSQL pool, and checks schema
compatibility at startup. Apply schema changes with the separate `migrate`
command. History collection starts only when both the database and `API_TOKEN`
are configured. Worker publication uses `API_SERVICE_TOKEN` with the same shared
credential value. REST submission and viewing are public for now; A2A,
cancellation, and worker publication require that credential.

Sources: [API startup](../cmd/api/main.go),
[history collection and processing](../cmd/api/history.go),
[snapshot projection](../internal/schedulerhistory/transform.go),
[worker capture](../internal/agent/activity.go), and
[execution history](execution-history.md).

## What the tests establish

| Layer | What it exercises |
| --- | --- |
| Unit and Temporal workflow tests | Contract validation, routing, retry/visit limits, candidate identity, diagnostics, session isolation, and reconciliation failures |
| Isolated integration stack | Real Git and Temporal with deterministic model/GitHub substitutes: CI failure and revision, PR reuse, worker replacement, and persisted-history replay |
| Recorded real PR smoke | Earlier deployed workflow configuration, live coding/commit/push, PR-triggered CI, returned PR URL, and review |
| Real recovery test | Active uncommitted work survives normal coder pod replacement across nodes; a fresh session completes attempt 2 with one commit and one PR |

Run the automated checks using [README verification instructions](../README.md#verify).
The [integration test](../tests/integration/factory_test.go) checks the combined
mock flow. Recorded live results are separate:
[PR smoke](superpowers/verification/2026-10-17-pr-smoke.md) and
[worker recovery](superpowers/verification/2026-10-17-worker-recovery.md).
Those dated reports describe the revision tested at the time, rather than live
verification of the current branch. See the [historical records guide](superpowers/README.md).

A deliberate live GitHub CI failure followed by repair from a real coder has not
yet been exercised. Automated tests cover that routing and feedback path; neither
those tests nor a successful smoke job guarantee a model can fix every task.
