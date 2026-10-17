# Workflow and worker contract, version 1

Status: implemented initial contract. This supplements
the [factory design](2026-10-17-configurable-factory-design.md).
The [development workflow example](../../../config/workflows/software-change.yaml) is the complete
YAML shape. These files define the initial language; they are not a
general-purpose workflow framework.

## Submission

New HTTP submissions have `job_id`, `workflow`, and `inputs`. The API generates
an ID when omitted. The workflow defaults to the configured default workflow.
Input fields are declared by the selected workflow, not globally by the factory.
For the development workflow, use the submission example in the factory design.

A2A uses `messageId` for existing deduplication and
`metadata.factory.workflow` plus `metadata.factory.inputs`. If `inputs.task` is
absent, joined user text parts supply it; an explicit input takes precedence.
HTTP and A2A then use the same submission validation. User text supplies `task`
only when the selected workflow declares it. Top-level HTTP `task` and
`max_rounds`, and A2A `metadata.factory.max_rounds`, are not supported; revision
limits belong to workflow YAML. The original PoC pipeline has been removed at
the user's request; there are no pre-v1 jobs to preserve.

The API resolves defaults and records normalized inputs, workflow definition,
resolved worker/persona descriptors, and a digest in Temporal's start input.
Duplicate IDs address the first accepted job; configuration validation does not turn a
duplicate into a new execution. Definition/configuration errors are HTTP 400 or
equivalent A2A invalid-parameter errors. An unknown workflow is a validation
error, not an attempt to start a nonexistent Temporal workflow type.

## Workflow YAML

Top-level fields are `schema_version`, `name`, `start`, `outcomes`, `inputs`,
`defaults`, and `steps`. Version 1 rejects unknown fields. Step order is used
for readability, not as an implicit transition: `start` and `routes` control
execution. Step IDs are unique and use letters, digits, underscores, or hyphens;
the `end:` prefix is reserved for terminal targets.

An input declaration contains `type`, optional `required`, and at most one of
`default` or `default_from`. Initial types are `string`, `url`, `repository_url`,
and `git_branch`. Values are strings; reject undeclared inputs and wrong types.
Required strings must be nonblank; URLs must be absolute HTTP(S) URLs. Repository
URLs must use HTTPS and identify a GitHub repository in this initial integration;
they contain no embedded credentials. Git branches must be valid branch refs
and cannot begin with `-`. Preparation rejects a working branch equal to the
base branch. `issue_url` has no fixed hostname/path requirement.

Optional inputs may be absent. An absent value is distinct from an empty string.
`default_from: job.working_branch` is the only computed input default initially;
it produces `factory/<job-id>`. It is an explicit built-in, not interpolation.
Input defaults are checked against their declared types.

Defaults/step overrides are `timeout`, `schedule_timeout`, `attempts`,
`max_visits`, and `on_limit`. The example specifies all defaults. A definition
without explicit defaults uses 15m, 45m, 2, 1, and `end:changes_requested`
respectively; therefore it must declare that outcome or override `on_limit`.
Durations use Go duration notation and must be positive; schedule timeout must
cover at least one execution timeout. Attempts are 1–10 and visits are 1–100.
Temporal owns retry backoff; there is no second application retry loop.

A step contains `id`, `operation`, `worker`, `with`, `routes`, optional `poll`,
and optional default overrides. Agent operations additionally require `persona`; non-agent
operations reject that field rather than treating it as an implicit prompt.
Operation names are a registered set. Worker and persona references resolve to
supplied descriptors. Every possible business outcome of the operation must
have exactly one route, except the pending outcome handled by `poll`. Targets are another step ID or
`end:<declared-outcome>`. Unknown outcomes fail as contract errors.

Each entry increments that step's visit count and schedules an activity. An
activity retry does not increment visits. Attempting entry beyond the bound
finishes at `on_limit` without invoking the worker. All step visit counts are
finite, so backward routes cannot loop forever. At most 100 steps are allowed
in one definition; nested workflows/loops are unnecessary in the initial model.

`poll` declares a pending `outcome`, positive `interval`, and overall `timeout`.
It is valid only for an operation that declares a pending outcome. The briquettes
records an absolute deadline with Temporal's workflow clock on step entry. On
pending, it waits using a durable Temporal timer, then schedules another short
activity with the same resolved inputs. Each poll has its own stable activity
identity under that step visit; infrastructure attempts retry that poll alone.
Polling does not consume more step visits or change inputs. The deadline covers
discovery, timers, queueing, and inspection retries; the briquettes bounds waits and
outstanding polls by the remaining time. Deadline exhaustion fails the current
step as a CI-wait timeout, rather than sending an agent back to rewrite code.
Nonpending outcomes follow normal routes. No worker sleeps between polls.

## Input binding

Each `with` field is either `{value: <literal>}` or
`{from: <reference>, default: <optional-literal>}`. Do not interpolate reference
strings inside text. The operation defines permitted field names and types;
the loader resolves bindings into concrete activity input types.

Reference forms are deliberately limited:

| Reference | Meaning |
| --- | --- |
| `inputs.<name>` | Normalized job input |
| `incoming.<field>` | A field of the immediately preceding completed step result |
| `steps.<step-id>.<field>` | An exported field of the named step's latest completed visit |

`default` applies only when a value is absent, not when it has an unexpected
type. A reference must name a declared input/export with the correct type.
Bindings that may execute before their source exists need a default or an
operation field documented as optional. The validator checks availability on
the permitted paths; runtime resolution also fails clearly on missing required
data. No arbitrary JSON paths, functions, environment reads, or field coercion.

On entry to `implement`, `incoming.feedback` is absent after preparation and
contains the current rejection after failed checks or review. A retry receives
the identical resolved input, not a newly read source result. Named outputs
retain earlier visits for history, while the latest result replaces that step's
export. Only explicit bindings enter a worker request; history is not injected.

## Worker routing and non-agent activities

`worker` selects a configured execution target/task queue, not an LLM. Worker
descriptors declare their ID, queue, revision, supported operations, workspace
ownership, and allowed personas. A worker may register only ordinary activities,
only agent activities, or both. It does not need harness configuration unless
it executes agent operations.

The example routes prepare/commit/push to the coder worker because it
owns that private workspace. Those activities execute Go/Git code directly.
Checks inspect GitHub CI through the `gh` CLI on a separate `github` worker;
only implementation and review launch agents and specify a persona. Workspace ownership remains
`(job ID, persona ID)` where a persona workspace is involved; worker routing and
workspace ownership are distinct. Preparation uses the worker's configured
workspace owner, and agent requests must match that owner. Artifact-consuming
non-agent workers can operate on a materialized candidate without mounting the
source persona's PVC.

To add a custom non-agent operation, implement its typed Go activity, register
it with a worker under a stable Temporal name, add its input/output/outcome
contract to the explicit dispatcher/validator, and advertise the capability in
the worker descriptor. Workflow YAML can then select it with the existing
bindings, routes, loop bounds, and retry controls. No reflection or dynamically
loaded plugins are needed. External side effects still require idempotency.

## Persona descriptor and prompts

The API's descriptor catalog maps worker IDs to execution targets and persona
IDs to configuration revisions, instructions, and permitted agent result
contracts. Workers advertise supported operations. Instructions may be authored in a separate file;
the loader resolves the text before snapshotting. Native CLI/MCP configuration,
credentials, and workspace roots belong to the worker, not workflow YAML.
Workers verify their identity/revision on all requests and the permitted
persona/revision on agent requests. Prompt construction applies only to agent
operations. Other operations do not construct prompts or start agent sessions.

Prompt construction has fixed, labeled sections in this order:

1. Persona instructions from the pinned descriptor.
2. Step instructions (`with.instructions`).
3. Task (`with.task`).
4. Optional Trollee issue URL (`with.issue_url`).
5. Explicit feedback and selected candidate/check metadata.
6. Worker-generated workspace/retry information and required response contract.

The worker presents task text, issue references, and feedback as task data,
not additions to permissions. Artifacts are materialized locally with verified
digests. Logs and conversations from previous invocations are not prompt inputs.
No prompt text is emitted as a new instruction to another persona automatically.

`agent.run` declares `result_contract` as `implementation`, `review`, or `report`.
The worker validates structured responses against that contract. Invalid JSON
is an activity failure, not rejection or approval. Implementation/report use
`completed`; review uses `approved` or `changes_requested`. Review requires
nonblank actionable feedback on rejection. Report outputs do not need Git.
Trollee issue reading uses a persona's configured tools; this contract does not
install a Trollee integration or promise snapshot consistency for remote issues.

Implementation's model response requires `summary` and `commit_message`. The
worker validates and durably records the accepted answer, then mechanically commits
the owned workspace under the same lease. Success requires HEAD to match the
returned candidate and no tracked or nonignored untracked changes. Ignored build
products may remain. The model does not commit or push. The proposed message must
be nonblank UTF-8 text, at most 8 KiB, without NUL bytes; multiline messages are
supported. The commit SHA is the checkpoint; no full-worktree archive is created.

A retry before answer acceptance starts a fresh agent session with partial edits.
After acceptance it skips the agent and resumes commit reconciliation. A prepared
commit is pinned and recorded before updating the branch. Retry accepts either the
recorded parent (finish the branch update) or prepared candidate (already committed),
and rejects unexpected edits or branch movement without erasing files.

## Activity messages and results

Use separate input/result structs per operation, with shared data-only types.
The following are the fields of the initial wire contracts, not a single generic
payload with unrelated optional fields. Operation-specific messages embed the
invocation fields; the SDK supplies attempt number and cancellation context.

| Shared type | Fields |
| --- | --- |
| Invocation | `job_id`, `step_id`, `visit`, `worker_id`, `worker_revision`, `workflow_digest` |
| Agent identity | `persona_id`, `persona_revision`; included only in agent inputs |
| Workspace ID | `job_id`, `persona_id`; resolved to a local path only by its owner |
| Artifact reference | Opaque `id`, SHA-256 `digest`, `media_type`; no producer-local path |
| Candidate | `repository`, `base_commit`, `commit`, `working_branch` |
| Check report | `status`, `feedback`, `candidate_commit`, `workflow`, `run_id`, `run_attempt`, `run_url`, job names/conclusions/URLs |

Shared candidate fields refer to exact immutable commits in the canonical GitHub
repository. All workers use the same configured Git transport (including proxy
rewrites). A receiving worker fetches the candidate SHA and checks out that SHA
detached, verifying the recorded baseline is an ancestor. Publishing remains an
explicit `git.push` step: remote consumers require it to have completed and never
fall back to a moving branch tip, an implicit push, or a Git bundle.
Each activity result has `outcome` plus its operation's typed exported fields:

| Operation | Input fields under `with` | Outcomes | Exported fields |
| --- | --- | --- | --- |
| `workspace.prepare` | `repository`, `base_branch`, `working_branch` | `completed` | `workspace`, `base_commit` |
| `agent.run` (implementation) | `instructions`, `task`, optional `issue_url`, `feedback` | `completed` | `summary`, `commit_message`, `candidate` |
| `agent.run` (review) | `instructions`, `task`, `candidate`, optional `issue_url`, `checks` | `approved`, `changes_requested` | `summary`, `feedback` |
| `agent.run` (report) | `instructions`, `task`, optional `issue_url`, `feedback` | `completed` | `summary`, `report` |
| `git.commit` | `commit_message` | `completed` | `candidate` |
| `github.ci.inspect` | `candidate`, `workflow`, `event`, `required_jobs` | `pending`, `passed`, `failed` | `checks`, `feedback` |
| `patch.export` | `candidate` | `completed` | `patch` |
| `git.push` | `candidate` | `completed` | `repository`, `working_branch`, `commit` |

All `agent.run` variants additionally require `result_contract`. Workspace
identity combines the job ID with the worker's configured workspace owner (and
must match the selected persona for agent steps), never a caller-supplied path.
Preparation initializes repositories. Implementation commits before completion;
standalone `git.commit` also commits its prepared owner workspace. Both use the
same service with separate recovery identities. They validate the proposed message
and pass it as data through a worker-owned file, never shell syntax. The accepted
answer, input digest, parent, and prepared commit identity support recovery on the
owning PVC; Git objects retain the exact committed tree and metadata without a
second repository copy. Trusted worker configuration supplies author identity.
`git.push` consumes the committed candidate and stays an explicit workflow step.
Report invocations can initialize an empty working directory without a repository
preparation step. Review imports the specified candidate into the receiving
worker's managed checkout and preserves notes outside that checkout. CI
inspection needs no checkout or persona workspace.
When supplied, check metadata must name the reviewed candidate commit.
Artifacts and candidates must belong to the requesting job; a binding cannot
import another job's private workspace by supplying its ID.

The dispatcher uses an explicit operation switch and typed decoding/validation;
do not introduce reflection, dynamic Go plugins, or a universal worker manager.
Small maps in the YAML representation describe author-defined inputs and routes;
they do not replace concrete Git/harness/check contracts throughout the code.

## GitHub CI inspection through gh

The example assumes GitHub Actions runs on job-branch pushes. It inspects
`ci.yml` and requires a job named `test`; these are example repository settings,
not hardcoded application values. The worker uses `gh run list` and `gh run view`
with JSON output and explicit repository arguments. It passes command arguments
directly, not through a shell. A dedicated deployment-supplied `gh` credential
provides read access to the relevant Actions runs/jobs. Neither the Git proxy
nor a persona prompt supplies that access.

Discovery matches canonical repository, exact candidate commit SHA, working
branch, configured workflow file/ID, and event. Paginate/filter results instead
of treating an arbitrary recent-results window as proof that no run exists.
If multiple runs match, inspect the newest by creation time, with run ID as a
tie-breaker, and its latest attempt. Within one inspection, read job details
for that selected attempt and return its identity in the report. Never accept
an unrelated green run or another commit. Once the step completes, its recorded
result is the decision used by later steps; later GitHub reruns do not silently
rewrite history.

No run, a queued run, or an in-progress run returns `pending`. `passed` requires
a completed successful workflow and successful completion of every configured
required job; missing required jobs and skipped/neutral conclusions cannot
produce approval. A completed failure produces `failed` with a concise summary
and run/job URLs. A cancelled run, authentication failure, or missing required
job in an otherwise successful completed run is an explicit operational/config
failure, not a reason to ask an agent to revise code. Transport/rate-limit
failures use the activity retry policy. Failed-job log excerpts may be published
as bounded artifacts and included in feedback when available; a CI failure
remains reportable when logs cannot be retrieved.

Discovery/polling only reads results; it does not dispatch CI or request reruns.
The polling deadline also covers workflows that never start due to branch/path
filters or require a PR event. Cancellation stops local inspection/polling; it
does not cancel the GitHub run. Adding a different CI implementation is a new
typed operation, not a change to the engine's bindings/routes/retry model.

## Results and limits

Job progress reports workflow name/digest, current step/worker, persona when
applicable, visit, and Temporal execution state. The result reports terminal
outcome plus a bounded
ordered history of invocation identities, named outcomes, and exported artifact
references. Large responses and logs live in artifacts. No cross-job workspace
paths or credentials appear in the result.

Default application limits are 256 KiB per YAML file, 1 MiB for a resolved
definition/descriptor snapshot, 16 KiB per submitted string input, and 64 KiB for
a resolved activity result. An oversized structured result is an explicit error;
large content must be published as an artifact. Limit overrides belong to trusted
application configuration, not job submissions.

Schema tests must validate the checked-in example and reject misspellings,
missing routes, invalid bindings, and persona capability mismatches. Temporal
tests must cover pending polls without extra loop visits, absent/unrelated runs,
the exact commit/workflow match, CI-wait deadline, rejection through both CI
and review, loop exhaustion, and a push failure that never schedules
implementation again. Prompt tests verify
that only selected inputs appear and that no prior session is resumed.

CLI references: [gh run list](https://cli.github.com/manual/gh_run_list),
[gh run view](https://cli.github.com/manual/gh_run_view).
