# Workflow and worker contract, version 1

Historical snapshot: this document describes an earlier implementation and
contains superseded configuration and activity contracts. Use the
[current workflow and worker contract](../../workflow-contract.md).

Original status: implemented initial contract. This supplements
the [factory design](2026-10-17-configurable-factory-design.md).
The [development workflow example](../../../config/workflows/software-change.yaml) is the complete
YAML shape. These files define the initial language; they are not a
general-purpose workflow framework.

## Submission

HTTP submissions require top-level `repository`, `base_branch`, and `workflow`,
with optional `job_id` and a workflow-defined `inputs` map. The API generates an
ID when omitted. It reads `.midnight/workflows/<workflow>.yaml` from the requested
base branch through the configured Git transport. The declared workflow name
must match the filename selection; there is no default workflow or local fallback.

A2A uses the same fields under `metadata.factory` and `messageId` for existing
deduplication. Both transports require explicit workflow inputs; user message text
does not fill `inputs.task`. Unknown inputs, missing required values, and invalid
types reject submission. `task` is an ordinary string input when declared.

The API freezes normalized inputs, the definition, source commit/path, request
context, selected worker descriptors, and a digest in Temporal's start input.
Valid duplicate IDs address the first accepted job. Invalid locator/source or
configuration errors are HTTP 400 or equivalent A2A invalid-parameter errors;
transport failures are service errors. Loading has a 30-second timeout and a
256 KiB YAML limit. Source pinning applies to configuration, without changing
subsequent checkout branch/candidate behavior.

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
and optional default overrides. Agent operations select a literal
`with.result_contract` of `implementation`, `review`, or `report`.
Operation names are a registered set. Worker references resolve to independent
deployment-owned descriptors. Every possible business outcome of the operation must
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
| `inputs.<name>` | Normalized workflow-declared input |
| `request.repository` | Validated top-level repository URL |
| `request.base_branch` | Validated top-level branch name |
| `request.workflow` | Selected workflow name |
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

`worker` selects a deployment-owned descriptor from `WORKER_DIR` (default
`config/workers`), with ID supplied by the YAML filename. It declares queue,
revision, supported operations, and optional workspace owner. `WORKER_ID` selects
the descriptor for worker startup; the API uses the same descriptors for routing
and validation. No workflow catalog is needed at startup. Workflow YAML cannot
change worker queues, handlers, credentials, or storage ownership.

The example routes checkout, implementation, and push to coder, and exact
candidate checkout/review to reviewer. PR/CI operations run on GitHub without an
agent harness. Workspace identity is `(job_id, owner_id)`. Code-consuming agents
bind the `workspace` output of a prior checkout on their own worker; validation
requires that checkout to precede the agent on every path.

To add a custom non-agent operation, implement its typed Go activity, register
it with a worker under a stable Temporal name, add its input/output/outcome
contract to the explicit dispatcher/validator, and advertise the capability in
the worker descriptor. Workflow YAML can then select it with the existing
bindings, routes, loop bounds, and retry controls. No reflection or dynamically
loaded plugins are needed. External side effects still require idempotency.

## Agent instructions and prompts

Workers exposing `agent.run` register implementation, review, and report typed
handlers. The workflow chooses the result contract and explicitly binds task,
feedback, checkout, and other context. Native CLI/MCP configuration, credentials,
and workspace roots remain private deployment configuration.

Instruction filenames are relative to `.midnight/instructions/` in the executing
worker's checkout, for example `instruction_files: {value: [IMPLEMENT.md]}`.
Review reads from the exact candidate checkout. Files must stay within that root,
including symlink targets, and contain UTF-8 text with at most 64 KiB combined.
Missing/invalid files prevent agent invocation. Inline instructions remain optional.

Prompts include the fixed execution protocol, ordered project instruction files,
optional inline instructions, task data, and explicit execution context. Existing
worker-owned commit/publication and review immutability rules remain unchanged.
Task, repository, issue, and feedback content do not grant tools or permissions.

## Activity messages and results

Use separate input/result structs per operation, with shared data-only types.
The following are the fields of the initial wire contracts, not a single generic
payload with unrelated optional fields. Operation-specific messages embed the
invocation fields; the SDK supplies attempt number and cancellation context.

| Shared type | Fields |
| --- | --- |
| Invocation | `job_id`, `step_id`, `visit`, `worker_id`, `worker_revision`, `workflow_digest` |
| Workspace ID | `job_id`, `owner_id`; resolved to a local path only by its owner |
| Artifact reference | Opaque `id`, SHA-256 `digest`, `media_type`; no producer-local path |
| Candidate | `repository`, `base_commit`, `commit`, `working_branch` |
| Check report | `status`, `feedback`, `candidate_commit`, `results` containing check/status identities, states, conclusions, and URLs; V1 workflow/run/job fields are retained for historical results |

Shared candidate fields refer to exact immutable commits in the canonical GitHub
repository. All workers use the same configured Git transport (including proxy
rewrites). A receiving worker fetches the candidate SHA and checks out that SHA
detached, verifying the recorded baseline is an ancestor. Publishing remains an
explicit `git.push` step: remote consumers require it to have completed and never
fall back to a moving branch tip, an implicit push, or a Git bundle.
Each activity result has `outcome` plus its operation's typed exported fields:

| Operation | Input fields under `with` | Outcomes | Exported fields |
| --- | --- | --- | --- |
| `git.checkout` | Either `repository`, `base_branch`, `working_branch` or `candidate` | `completed` | `workspace`, `base_commit` |
| `agent.run` (implementation) | `checkout`, `task`, optional `instructions`, `issue_url`, `feedback` | `completed` | `summary`, `commit_message`, `candidate` |
| `agent.run` (review) | `checkout`, `task`, `candidate`, optional `instructions`, `issue_url`, `checks` | `approved`, `changes_requested` | `summary`, `feedback` |
| `agent.run` (report) | `task`, optional `instructions`, `issue_url`, `feedback` | `completed` | `summary`, `report` |
| `git.commit` | `commit_message` | `completed` | `candidate` |
| `github.pr.create` | `candidate`, `base_branch`, `title`, `body` | `completed` | `url` |
| `github.ci.inspect` | `candidate` | `pending`, `passed`, `failed` | `checks`, `feedback` |
| `patch.export` | `candidate` | `completed` | `patch` |
| `git.push` | `candidate` | `completed` | `repository`, `working_branch`, `commit` |

All `agent.run` variants additionally require `result_contract` and accept optional
`instruction_files`: an ordered list of paths relative to the fixed `.midnight/instructions/`
directory in the worker's checkout. For example,
`instruction_files: {value: [IMPLEMENT.md]}` loads `.midnight/instructions/IMPLEMENT.md`;
a review step can choose `[REVIEW.md]` to load `.midnight/instructions/REVIEW.md` instead.
Filenames and subdirectories under `.midnight/instructions/` are arbitrary; no files are
discovered automatically. Inline `instructions` are optional and add step-specific
guidance after project files when supplied. The bundled `software-change` flow
selects `IMPLEMENT.md` and `REVIEW.md` without default inline instructions.
The agent activity loads the listed files from its local working directory before
invocation, under the workspace lease. Implementation reads its retained working
checkout; review reads its exact candidate checkout. Files supplement the prompt
in list order after the execution protocol and before inline step instructions.
Configured files must be regular UTF-8 text files with at most 64 KiB of combined
contents. Absolute paths, traversal, and symlinks escaping `.midnight/instructions/` are rejected.
Missing or invalid files fail before the harness runs. Report steps can use files
already present in their workspace; a report-only workspace starts empty.
Paths are part of the frozen execution and input digest. Contents are read on each
fresh invocation, so implementation retries see retained project edits and review
reads the candidate's version. Recovery using an accepted answer or completion
receipt keeps its existing behavior and does not rerun or reread agent instructions.

Workspace
identity combines the job ID with the worker's configured workspace owner,
never a caller-supplied path.
The workspace manager automatically creates and locks the job/owner directory.
`git.checkout` initializes repositories independently of agent invocation. Coding
checkout creates the baseline and working branch once, preserving partial edits
on retries. Candidate checkout selects the exact published SHA detached, reuses a
matching checkout on retry, and replaces only `candidate/` for a later candidate.
Implementation and review require `checkout` to reference a preceding
`git.checkout` step's `workspace` output on the same worker, without a literal or
fallback. That checkout must run on every path to the agent; implementation needs
branch checkout, and review needs candidate checkout. Agents verify the workspace
identity and local checkout before invocation. A missing or incorrect checkout is
an error, never an implicit fetch or reset. Activity retries do not rerun successful
checkout steps. Feedback returns directly to implementation; each revised candidate
reaching review passes through checkout again.
Implementation commits before completion;
standalone `git.commit` also commits its prepared owner workspace. Both use the
same service with separate recovery identities. They validate the proposed message
and pass it as data through a worker-owned file, never shell syntax. The accepted
answer, input digest, parent, and prepared commit identity support recovery on the
owning PVC; Git objects retain the exact committed tree and metadata without a
second repository copy. Trusted worker configuration supplies author identity.
`git.push` consumes the committed candidate and stays an explicit workflow step.
Report invocations can initialize an empty working directory without a repository
checkout step. Review consumes the specified candidate already checked out in the
receiving worker's workspace and preserves notes outside that checkout. CI
inspection needs no checkout or agent workspace.
When supplied, check metadata must name the reviewed candidate commit.
Artifacts and candidates must belong to the requesting job; a binding cannot
import another job's private workspace by supplying its ID.

The dispatcher uses an explicit operation switch and typed decoding/validation;
do not introduce reflection, dynamic Go plugins, or a universal worker manager.
Small maps in the YAML representation describe author-defined inputs and routes;
they do not replace concrete Git/harness/check contracts throughout the code.

## GitHub publication and CI through gh

`github.pr.create` consumes an already-pushed exact candidate and explicit PR
metadata. It checks the branch SHA and reconciles matching repository/head/base
PRs before creating. Lost replies and concurrent duplicate creation reconcile to
the existing open PR URL. Closed, merged, ambiguous, or mismatched PRs fail;
no force push, branch deletion, or merge is performed. Title uses the first
nonblank task line, bounded to 256 runes. Placement belongs to the workflow.

`github.ci.inspect` accepts only `candidate` and schedules `InspectGitHubCIV2`.
It paginates reported check runs, suites, and commit statuses for the exact SHA.
Latest check execution within app/suite/name and latest status per context win.
An observed failure returns `failed`; absent or unfinished checks return
`pending`; a nonempty set of all-success results returns `passed` only when
no discovered suite is pending or failed. Skipped/neutral/cancelled checks do
not count as success. Unknown states and authentication/configuration problems
are errors; transport/rate-limit failures retry. Failure feedback contains
check names, URLs, available annotations, and bounded failed Actions logs.

This intentionally simple policy cannot determine whether an expected check is
still undiscovered or will appear later. It neither reads required-check rules
nor needs a repository policy file. Bounded workflow polling handles pending;
inspection never dispatches workflows or reruns. Completed results are recorded
in Temporal and later external changes do not rewrite them. Old frozen V1
activity calls retain their original inputs for replay; newly loaded workflow
configuration rejects `workflow`, `event`, and `required_jobs`.

The separate GitHub worker needs contents/checks/statuses/Actions read access
and pull requests read/write access. The coder does not receive that token.
See the [revision design](2026-10-17-deployment-revisions-design.md) for scope.

## Results and limits

Job progress reports workflow name/digest, current step/worker, visit, and Temporal execution state. The result reports terminal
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
missing routes, invalid bindings, and worker capability mismatches. Temporal
tests must cover pending polls without extra loop visits, absent/unrelated runs,
the exact commit/workflow match, CI-wait deadline, rejection through both CI
and review, loop exhaustion, and a push failure that never schedules
implementation again. Prompt tests verify
that only selected inputs appear and that no prior session is resumed.

CLI references: [gh run list](https://cli.github.com/manual/gh_run_list),
[gh run view](https://cli.github.com/manual/gh_run_view).
