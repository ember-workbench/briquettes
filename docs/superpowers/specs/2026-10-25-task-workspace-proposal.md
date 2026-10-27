# Repository task workspace proposal

Terminology superseded on 2026-10-27: the saved workflow/input preparation is a
**plan**. Initial persistence is covered by the run API cleanup; the draft editing
and workspace UI described below remain unimplemented future work.

Status: discussion proposal, preserved for later consideration. Implementation
has not been authorized. Date: 2026-10-25. Implementation context: `e7a2aa9`.

## Purpose

Let users capture work, develop its instructions over time, and execute it from
the existing Briquettes dashboard. A task is the ticket describing the
work; a run is the execution that carries it out. Saving a task must not start
Temporal execution.

The initial discussion considered a main agent coordinating across repositories,
integrating Hermes, and absorbing Trollee. The narrower direction explored here
is a lightweight task workspace within Briquettes. Main-agent orchestration and a
Trollee migration are separate decisions.

## Preserved mock

The [interactive mock](../mockups/2026-10-25-task-workspace/index.html) captures the
latest iteration from this discussion. It includes running, completed, and draft
sample tasks, status filters, task details, run output, and task creation.

Open `index.html` directly in a browser, or serve the snapshot from the repository
root:

```sh
python3 -m http.server 8766 --bind 127.0.0.1 \
  --directory docs/superpowers/mockups/2026-10-25-task-workspace
```

Then open <http://localhost:8766/>. This avoids depending on the temporary
`output/mockups` files or the original preview server on port 8765.

All assets are included and use relative paths. The mock makes no API calls and
starts no real jobs. Edits and newly created tasks live only in page memory and
reset on reload. Completion and failure displays are sample data, not live status.

The snapshot copies the current dashboard HTML and stylesheet and adds only the
task interactions and styling. The visual reference is the approved Night console
direction documented in the [dashboard design](2026-10-22-dashboard-design.md),
as evolved in `internal/dashboard/static/`. The preserved stylesheet intentionally
does not follow future application changes.

## Workspace layout

The selected repository owns the task list. Keep the existing app header,
repository selector, dark palette, typography, spacing, and agent output layout.

The left pane contains:

- **New task**, with no separate Tasks navigation link above it.
- **To Do | Doing | Done** tabs, with counts for their respective task lists.
- A flat task list showing the task title, identity, workflow, and state. Runs
  are not separate entries or nested attempts in this first iteration.

The right pane contains **Details | Run** tabs for tasks that have started.
Unstarted tasks show only **Details**, in the same position, so the form does not
jump when switching between tasks with different states.

Remove the large desktop task header above those tabs. The selected task is
already identified in the left pane; its title is also a Details field. Preserve
a compact title on mobile, where the list and content may not be visible together.
Run identity, branch, start time, and execution status belong within Run.

Selecting an unstarted task opens Details. Selecting a running or completed task
opens Run. Starting a task switches to Doing and opens Run while preserving the
task as the selected work item.

## Task details and creation

Reuse the fields and workflow discovery behavior of the existing New Run form:

- Repository, supplied by the selected repository context.
- Workflow, selected from that repository's configured workflows.
- Task title and description.
- Working branch and any other inputs declared by the selected workflow.

Remove the separate **Issue URL** field from the proposed task experience: the
task itself supplies the work description. This UI decision does not remove the
existing `issue_url` input from the current REST API or workflow contracts.

The mock hardcodes the two example workflows and their fields. A production
implementation must retain the existing schema-driven input discovery, rather
than treating this sample form as a new fixed workflow contract.

**Save task** persists the work request without starting it. Users can reopen
unstarted tasks and develop their details over time. **Create & start** saves a
task and requests its execution in one interaction; immediate execution does not
bypass task persistence. An existing draft uses **Start task**.

Started tasks show their submitted details read-only in this mock. Editing those
details after starting was left outside the initial iteration. Required fields
must be complete before execution; exact draft validation rules remain to be
specified.

## First iteration lifecycle

Keep the first version intentionally small:

| Task list | Meaning | Right pane |
| --- | --- | --- |
| To Do | Saved work that has not started | Details form |
| Doing | Execution is running, or stopped without completing the task successfully | Details and Run |
| Done | The associated run succeeded | Details and Run |

For this iteration, one task has at most one associated run. A successful run
places the task in Done. A failed run stays in Doing with the failure visible;
it must not be presented as successfully completed. Exact handling of cancellation,
termination, and timeouts needs to be settled before implementation.

Automatic activity retries and implementation/review loops already happen within
one run. They do not create additional task entries or additional runs.

The initial mock has no retry, return-to-To-Do, explicit acceptance, or run-history
controls. Existing run progress, workflow activity, agent visit tabs, saved/live
output, and failure details remain the execution view to reuse.

## Deferred task and run distinction

A task may eventually require another execution after a failed attempt, revised
instructions, or an unsatisfactory result. In that version, the task's lifecycle
would be independent of each run's result, and one task could retain several
immutable execution attempts. A return-to-To-Do action and explicit completion
could become useful.

That concern was discussed and deliberately deferred so the first iteration can
remain simple. The earlier nested run tree and separate Tasks/Runs sidebar tabs
were superseded by the task list and right-pane Details/Run views. They are not
the proposed initial navigation.

## Approaches considered

| Approach | Tradeoff | Discussion outcome |
| --- | --- | --- |
| Keep Trollee as the work tracker | Supplies boards, comments, labels, and work independent of executions, but requires another application and integration | Still an option; no retirement or data migration authorized |
| Absorb Trollee into Briquettes | Reuses its ticket functionality, but involves its Fiber API, database layer, React frontend, contracts, and existing data | Larger than the immediate need |
| Save editable tasks around Briquettes's existing submission flow | Fits capture, refinement, and execution in one interface; initially omits richer project tracking | Direction explored in the final mock |

Traditional columns and a dashboard of task widgets were also considered. The
final exploration retains Briquettes's existing split-pane layout and uses tabs to
filter task state rather than adding a kanban board or widget system.

## Existing capabilities and likely implementation work

Briquettes already freezes accepted inputs, workflow definitions, worker selections,
and agent settings into the Temporal start snapshot. History collection also
stores `accepted_snapshot` in PostgreSQL. A saved draft introduces an editable
record before submission; it does not fill a gap in how accepted runs retain
their inputs.

Likely work, if this proposal is taken forward:

1. Add task persistence through ordered SQL migrations, including repository,
   workflow, editable inputs, and an optional linked job identity.
2. Define task creation, editing, listing, and starting in OpenAPI before
   implementing handlers. Reuse application validation and the existing
   submission path; regenerate transport code rather than editing it.
3. Make the start handoff recoverable. Temporal can accept a run before the API
   finishes recording the link, so repeated Start requests must recover the same
   job. A stable job ID and persisted dispatch intent are candidate mechanisms;
   the transaction and recovery design remains open.
4. Derive the proposed task lists from task/start state and execution results,
   with visible loading, unavailable, and failure states rather than assuming
   missing execution data means success.
5. Integrate the task list and Details form with the current run renderer and
   navigation. Specify repository/task URLs and refresh behavior.
6. Verify migrations, API contracts, duplicate/concurrent starts, partial start
   recovery, and navigation between tasks without mixing output.

This was assessed qualitatively as a moderate feature spanning persistence, API,
and dashboard, substantially smaller than absorbing Trollee or adding a main
agent. No implementation estimate or delivery commitment was agreed.

## Decisions to settle before implementation

- How direct REST/A2A submissions fit the task model, and where existing runs
  without tasks remain accessible. Do not silently remove existing submission
  behavior or invent historical tasks.
- Whether To Do distinguishes drafts from fully validated, ready work, and what
  fields are required to save a draft.
- Task storage requirements when database-backed history is not configured.
- Start idempotency, dispatch recovery, and the projection of run status.
- Cancellation, timeout, termination, and unavailable-status behavior.
- Task deletion or archival, authorization, and handling repositories or workflows
  removed from configuration.

No general trigger language, automatic board-transition dispatch, scheduling,
dependencies, comments, labels, cross-repository initiatives, main-agent runtime,
or multiple-run recovery is included in this first iteration.

## Related examples discussed

These were useful comparisons, not selected dependencies:

- [Linear agent sessions](https://linear.app/developers/agent-interaction) separate
  agent execution state from the underlying issue.
- [Vibe Kanban task creation](https://www.vibekanban.com/docs/core-features/creating-tasks)
  distinguishes saving work from creating and starting it.
- [GitHub agent management](https://docs.github.com/en/copilot/concepts/agent-capabilities/choosing-and-delegating-agent-work/agent-management)
  exposes execution sessions, logs, and review entry points.
- [Beads](https://github.com/gastownhall/beads) illustrates dependency-aware ready
  work, which was deferred here.
